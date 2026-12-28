// Package kiln starts Claude Code sessions that build specs and fix what monitors find, and lands their work on main.
//
// A session works in a tab of the terminal Rex, in a worktree of its own, and kiln leaves the work to it. What must
// not depend on a model's word, kiln does itself, each time the session ends its turn:
//
//	turn ends ─▶ committed? ─▶ reviewed? ─▶ put on main ─▶ gate ─▶ monitor's check ─▶ main
//	    ▲            │             │            │            │            │
//	    └────────────┴─────────────┴── what is missing, as the session's next message
//
// From the third step on, kiln goes by the session's last commit, and works in a checkout of its own. That is
// .kiln/work/.gate, and it stays from one gate to the next, for what tools keep there. The session's worktree and
// branch stay as the session left them, also once its work landed. What it changes after that is what lands next.
//
// Claude Code runs [Repo.Hook] at that moment, since kiln's plugin holds a Stop hook. The session still has all it
// learned, so it takes up a failure where it stands. It asks the developer in its own tab, and waits there. A review
// that the session starts before its work is committed is refused at once, by a PreToolUse hook. While the session has
// yet to hear from an agent or a workflow of its own, such as that review, its turn is not over.
//
//	repo, err := kiln.Open(ctx, ".")
//	job, err := repo.Build(ctx, "checkout") // a session starts on .kiln/specs/checkout.md
//	err = repo.Tick(ctx)                    // each monitor that is due looks for work, and sessions start on it
//
// An agent or a script hears what becomes of the jobs from [Repo.Wait] and [Repo.Events]. They and the board go by
// [JobNow.Needs] and [Ends], so all tell the same. A job that needs the developer takes none of its monitor's sessions.
//
// What becomes of a job's accept, its landing and its review stands in rules.go, for each thing that may happen to the
// job. All other code only says what happened.
//
// Work that changes what the project calls sensitive stops before main, and so does work whose spec or report is gone
// from there other than by the job. [Repo.Accept] lands it, in a process that outlives the board. A finished spec and
// the report of a fixed bug go from main with the work, in no other version than the session read.
//
// # What kiln keeps
//
// The directory .git/kiln holds book.json, where each job stands, and log.jsonl, a line for each thing that happened.
// Every kiln process reads the book, changes it and writes it back under one lock, so no process holds state of its
// own. A kiln that is killed leaves at worst a job whose tab is open or closed. Its Lands says what was on its way to
// main. The next [Repo.Tick], or look of the board, goes on from there.
package kiln

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	// agents holds the developer's own agents.
	agents = claude.Agents
	// settings holds the [Config].
	settings = ".kiln/kiln.json"
)

// Config is .kiln/kiln.json, which kiln reads from main's tip. So no session can change the gate its work must pass, or
// what the developer wants to see first.
type Config struct {
	// Gate holds the commands that must pass before work lands, each run as a [script].
	Gate []string `json:"gate"`
	// Ask names folders and files, from the top of the repository. Work that changes any of them, or what a symlink
	// there leads to, waits for the developer.
	Ask []string `json:"ask"`
	// Review is the command that must have run on the work, such as "/code-review medium". It is a skill, and gets the
	// commits to review after its own arguments. "" asks for none. It has no default, since kiln tells each session
	// that the developer asks for the review.
	Review string `json:"review"`
	// Rounds is how often kiln sends work back before it waits for the developer. Claude Code ends a turn by itself
	// after 8 in a row.
	Rounds int `json:"rounds"`
	// Session is the shell command that starts a session, or goes on with one. It gets KILN_PROMPT, KILN_TITLE,
	// KILN_AGENT, KILN_EFFORT and KILN_SESSION, the ID of the session to go on with. KILN_BLOCK is its tab in Rex.
	Session string `json:"session"`
}

// Repo is a git repository that kiln works in.
type Repo struct {
	// Top is the top directory of the repository's main checkout.
	Top string
	// Waits is told what a call waits for, where another kiln may be at that for an hour. It may be nil.
	Waits func(what string)

	dir  string
	self string // the version of this kiln
	// The board looks each second for as long as it is open, so what a look reads comes from git's objects and Rex's
	// server, and starts no process.
	git    *git.Repo
	rex    *rex.Server
	events journal
}

// reviewer splits Review into the skill's name and its arguments.
func (c Config) reviewer() (skill, args string) {
	skill, args, _ = strings.Cut(strings.TrimPrefix(c.Review, "/"), " ")
	return skill, args
}

// Config reads .kiln/kiln.json at main's tip. It fails too where main lacks kiln's plugin, since a session's worktree
// holds only what main does, and no session works without the plugin.
func (r *Repo) Config(ctx context.Context) (Config, error) {
	c := Config{Rounds: 5, Session: claude.Session}

	for _, needed := range []string{settings, pluginDir} {
		if there, err := r.git.MainHolds(ctx, needed); err != nil {
			return c, err
		} else if !there {
			return c, fmt.Errorf("main holds no %s. Run kiln init, and commit it on main: %s", needed,
				r.ToCommit(needed))
		}
	}

	text, err := r.git.MainFile(ctx, settings)
	if err != nil {
		return c, err
	}

	read := json.NewDecoder(strings.NewReader(text))
	read.DisallowUnknownFields()

	if err := read.Decode(&c); err != nil {
		return c, fmt.Errorf(".kiln/kiln.json at main: %w", err)
	}

	if len(c.Gate) == 0 {
		return c, errors.New(`.kiln/kiln.json at main names no "gate", the commands that must pass before work lands`)
	}

	return c, nil
}

// Name is the repository's name.
func (r *Repo) Name() string { return filepath.Base(r.Top) }

// claim takes a lock that a kiln may hold for an hour, and waits for it until ctx ends. what is what this one does with
// it. The lock file holds that, so [Repo.Waits] can tell what another call waits for.
func (r *Repo) claim(ctx context.Context, name, what string) (unlock func(), err error) {
	told := ""

	for {
		unlock, err := r.tryClaim(ctx, name, what)
		if err != nil || unlock != nil {
			return unlock, err
		}

		by, err := os.ReadFile(r.path(name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // the lock of a job goes with it
			return nil, err
		}

		if told != string(by) && len(by) > 0 && r.Waits != nil {
			r.Waits(what + " waits for " + string(by))
		}

		told = string(by)
	}
}

// does writes into a lock file what the kiln that holds it does from now on.
func (r *Repo) does(name, what string) error {
	return os.WriteFile(r.path(name), []byte(what+", which began at "+time.Now().Format("15:04")), 0o600)
}

// effort is what an agent's file at main's tip sets, or "" for the developer's own.
func (r *Repo) effort(ctx context.Context, agent string) string {
	file := agents + "/" + agent + ".md"
	if name, ours := strings.CutPrefix(agent, "kiln:"); ours {
		file = pluginDir + "/agents/" + name + ".md"
	}

	text, _ := r.git.MainFile(ctx, file) // the agent may be the developer's own, or a plugin's

	return claude.Effort(text)
}

// tryClaim is claim for a caller that does not wait. It returns no unlock where another kiln holds the lock.
func (r *Repo) tryClaim(ctx context.Context, name, what string) (unlock func(), err error) {
	unlock, err = tryLock(ctx, r.path(name))
	if err != nil || unlock == nil {
		return nil, err
	}

	if err := r.does(name, what); err != nil {
		unlock()
		return nil, err
	}

	return unlock, nil
}

// Find finds the repository that holds dir, which may be in one of its worktrees. kiln may not be able to work there,
// which only [Repo.Off] does without.
func Find(ctx context.Context, dir string) (*Repo, error) {
	g, err := git.Find(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("kiln works in a git repository, and found none: %w", err)
	}

	return &Repo{Top: g.Top, dir: filepath.Join(g.Dir, "kiln"), self: Version(), git: g, rex: rex.NewServer()}, nil
}

// Open is [Find] for a repository that kiln can work in, and says what is missing in any other. It needs a main
// checkout that holds its .git, since the worktrees of jobs go there, and a commit on main.
func Open(ctx context.Context, dir string) (*Repo, error) {
	r, err := Find(ctx, dir)
	if err != nil {
		return nil, err
	}

	if !r.git.HasCheckout(ctx) {
		return nil, fmt.Errorf("kiln works in a clone with a checkout of its own, and not in a submodule or beside a "+
			"bare repository. This one is %s", r.git.Dir)
	}

	if _, err := r.git.MainTip(ctx); errors.Is(err, git.ErrMissing) {
		return nil, errors.New("kiln lands work on the branch main, and this repository has no commit there. Make a " +
			"first commit, or give your main branch that name: git branch -m <its name> main")
	} else if err != nil {
		return nil, err
	}

	return r, os.MkdirAll(r.dir, 0o755)
}

// lock takes the lock file at path, and waits for it until ctx ends. The lock goes when the process does.
func lock(ctx context.Context, path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	for {
		if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
			return func() { f.Close() }, nil
		}

		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("another kiln holds %s: %w", path, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// script runs a shell command in dir as it is written. The command is for sh, and runs with bash, whose pipefail has a
// pipe fail with any of its commands. Once ctx ends, it kills all that the command started. Where kiln itself is
// killed, [over] does that later. The command does not learn which job it runs for, since a kiln that it starts, as in
// a test, would act on that job.
func script(ctx context.Context, dir, command string, out, failed io.Writer, env ...string) error {
	// The shell itself notes who it is, before it becomes the command. So the note is there though kiln is killed.
	const noted = `{ LC_ALL=C TZ=UTC /bin/ps -o pid=,lstart= -p $$ >"$1"; } 2>/dev/null; ` +
		`exec /bin/bash --posix -o pipefail -c "$2"`

	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", noted, "bash", dir+runs, command)
	defer os.Remove(dir + runs)

	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(git.OutsideHook(os.Environ()), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "KILN" || strings.HasPrefix(name, "KILN_")
	})

	cmd.Env = append(cmd.Env, env...)
	cmd.SysProcAttr = &unix.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { _, err := endAll(cmd.Process.Pid); return err }
	// It prints into files. A pipe would break once kiln is killed, and could end the command, but not all it started.
	printed := func(to io.Writer) (f *os.File, done func() error, err error) {
		if f, err = os.CreateTemp("", "kiln-"); err != nil {
			return nil, nil, err
		}

		return f, func() error {
			_, err := f.Seek(0, io.SeekStart)
			if err == nil {
				_, err = io.Copy(to, f)
			}

			return errors.Join(err, f.Close())
		}, os.Remove(f.Name())
	}

	stdout, copyOut, err := printed(out)
	if err != nil {
		return err
	}

	stderr, copyFailed := stdout, func() error { return nil }
	if failed != out {
		if stderr, copyFailed, err = printed(failed); err != nil {
			return errors.Join(err, stdout.Close())
		}
	}

	cmd.Stdout, cmd.Stderr = stdout, stderr

	err = cmd.Run()
	if err := errors.Join(copyOut(), copyFailed()); err != nil {
		return err
	}

	exit := new(exec.ExitError)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &exit) && exit.ExitCode() == 128+int(unix.SIGPIPE):
		return fmt.Errorf("%w: a command in a pipe was cut off, since the next one had read enough. "+
			"If that is no failure, have the next one read all, as sed -n 1p does for head -1, "+
			"and grep for grep -q", err)
	}

	return err
}

// tryLock takes the lock file at path, or returns no unlock where another kiln holds it.
func tryLock(ctx context.Context, path string) (unlock func(), err error) {
	soon, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	unlock, err = lock(soon, path)
	if err != nil && soon.Err() != nil && ctx.Err() == nil {
		return nil, nil
	}

	return unlock, err
}
