// Package kiln starts Claude Code sessions that build specs and fix what monitors find, and lands their work on main.
//
// A session works in a tab of the terminal Rex, in a worktree of its own, and kiln leaves the work to it. What must
// not depend on a model's word, kiln does itself, each time the session ends its turn:
//
//	turn ends ─▶ committed? ─▶ reviewed? ─▶ rebased on main ─▶ gate ─▶ monitor's check ─▶ main
//	    ▲            │             │              │              │            │
//	    └────────────┴─────────────┴── what is missing, as the session's next message
//
// Claude Code runs [Repo.Hook] at that moment, since kiln's plugin holds a Stop hook. The session still has all it
// learned, so it takes up a failure where it stands. It asks the developer in its own tab, and waits there.
//
//	repo, err := kiln.Open(ctx, ".")
//	job, err := repo.Build(ctx, "checkout") // a session starts on .kiln/specs/checkout.md
//	err = repo.Tick(ctx)                    // each monitor that is due looks for work, and sessions start on it
//	err = repo.Accept(ctx, *job)
//
// # What kiln keeps
//
// The directory .git/kiln holds book.json, where each job stands, and log.jsonl, a line for each thing that happened.
// Every kiln process reads the book, changes it and writes it back under one lock, so no process holds state of its
// own. A kiln that is killed leaves at worst a job whose tab is open or closed, and the next [Repo.Tick] goes on from
// there.
package kiln

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
	"mvdan.cc/sh/v3/syntax"

	"github.com/fwilkerson/kiln/internal/ask"
	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	trunk    = "main"
	trunkRef = "refs/heads/" + trunk
	// agents holds the developer's own agents.
	agents = ".claude/agents"
	// settings holds the [Config].
	settings = ".kiln/kiln.json"
)

// defaultSession starts Claude Code, or goes on with a session of its own.
const defaultSession = `exec claude --permission-mode auto --name "$KILN_TITLE" ` +
	`${KILN_AGENT:+--agent "$KILN_AGENT"} ${KILN_EFFORT:+--effort "$KILN_EFFORT"} ` +
	`${KILN_SESSION:+--resume "$KILN_SESSION"} ` +
	`${KILN_PROMPT:+"$KILN_PROMPT"}`

// hookVars name the repository of a git hook to all that the hook runs. A gate or a check that runs git would then act
// on that repository, and not on the one it runs in.
var hookVars = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
	"GIT_PREFIX"}

// Config is .kiln/kiln.json, which kiln reads from main's tip. So no session can change the gate its work must pass.
type Config struct {
	// Gate holds the commands that must pass before work lands, each run as a [script].
	Gate []string `json:"gate"`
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

	dir string
	// objects is git, which answers what an object holds, and rex is Rex's server. The board looks each second for as
	// long as it is open, so what a look reads comes from these two, and starts no process.
	objects *ask.Program
	rex     *rex.Server
	// homes holds for each folder that a session worked in whether it is in this repository.
	homes  sync.Map
	events journal
	lacked lacked
}

// reviewer splits Review into the skill's name and its arguments.
func (c Config) reviewer() (skill, args string) {
	skill, args, _ = strings.Cut(strings.TrimPrefix(c.Review, "/"), " ")
	return skill, args
}

// Config reads .kiln/kiln.json at main's tip.
func (r *Repo) Config(ctx context.Context) (Config, error) {
	c := Config{Rounds: 5, Session: defaultSession}
	text, err := r.show(ctx, settings)
	if err != nil {
		return c, fmt.Errorf("main holds no .kiln/kiln.json: run kiln init, and commit what it writes: %w", err)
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
		if err != nil {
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

// effort is what an agent's file at main's tip sets, or "" for the developer's own. Claude Code reads that setting for
// a subagent, and not for a whole session: https://code.claude.com/docs/en/sub-agents
func (r *Repo) effort(ctx context.Context, agent string) string {
	file := agents + "/" + agent + ".md"
	if name, ours := strings.CutPrefix(agent, "kiln:"); ours {
		file = pluginDir + "/agents/" + name + ".md"
	}

	text, _ := r.show(ctx, file) // the agent may be the developer's own, or a plugin's
	head, _, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---")
	for line := range strings.Lines(head) {
		if value, ok := strings.CutPrefix(line, "effort:"); ok {
			return strings.TrimSpace(value)
		}
	}

	return ""
}

// holds is whether a folder is in one of the repository's worktrees. The folder may be gone, or in no repository. git
// says so once for each folder, since a folder stays where it is.
func (r *Repo) holds(ctx context.Context, dir string) bool {
	if dir == "" {
		return false
	}

	if ours, ok := r.homes.Load(dir); ok {
		return ours.(bool)
	}

	common, err := gitDir(ctx, dir)
	ours := err == nil && filepath.Join(common, "kiln") == r.dir
	// A git that could not run, or was stopped, says nothing of the folder.
	if exit := new(exec.ExitError); err == nil || ctx.Err() == nil && errors.As(err, &exit) {
		r.homes.Store(dir, ours)
	}

	return ours
}

// list names the files in a directory at main's tip.
func (r *Repo) list(ctx context.Context, dir string) ([]string, error) {
	id, tree, err := r.object(ctx, trunkRef+":"+dir)
	if errors.Is(err, ask.ErrMissing) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	// An entry is a mode, a space, a name, a zero byte, and an ID in half as many bytes as it has digits.
	var files []string
	for len(tree) > 0 {
		entry, rest, _ := bytes.Cut(tree, []byte{0})
		_, name, _ := strings.Cut(string(entry), " ")
		files = append(files, dir+"/"+name)
		tree = rest[min(len(id)/2, len(rest)):]
	}

	return files, nil
}

// object returns the ID of an object that git knows by a name, and what it holds.
func (r *Repo) object(ctx context.Context, name string) (id string, body []byte, err error) {
	head, body, err := r.objects.Ask(ctx, name)
	id, _, _ = strings.Cut(head, " ")
	return id, body, err
}

// show returns a file at main's tip, without its last line break.
func (r *Repo) show(ctx context.Context, path string) (string, error) {
	_, text, err := r.object(ctx, trunkRef+":"+path)
	return strings.TrimSuffix(string(text), "\n"), err
}

func (r *Repo) tip(ctx context.Context) (string, error) {
	id, _, err := r.object(ctx, trunkRef)
	return id, err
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

// Open finds the repository that holds dir, which may be in one of its worktrees.
func Open(ctx context.Context, dir string) (*Repo, error) {
	common, err := gitDir(ctx, dir)
	if err != nil {
		return nil, err
	}

	r := &Repo{Top: filepath.Dir(common), dir: filepath.Join(common, "kiln"), rex: rex.NewServer()}
	r.objects = ask.New(func() *exec.Cmd {
		cmd := exec.Command("git", "cat-file", "--batch")
		cmd.Dir, cmd.Env = r.Top, gitEnv()
		return cmd
	})

	return r, os.MkdirAll(r.dir, 0o755)
}

// git runs git in dir, and returns what it prints without the last line break. Once ctx ends, it asks git to end. A git
// that is killed leaves its lock files behind, and no other git then works there.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	var out, failed bytes.Buffer
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &out, &failed
	cmd.Env = gitEnv()
	cmd.Cancel = func() error { return cmd.Process.Signal(unix.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	// A git that did well may leave a hook's program running, which holds on to the output.
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(failed.String()+out.String()))
	}

	return strings.TrimSuffix(out.String(), "\n"), nil
}

// gitDir is the .git directory of the repository that holds dir. All worktrees of a repository share it.
func gitDir(ctx context.Context, dir string) (string, error) {
	return git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

// gitEnv is the environment for git. A git hook that runs kiln sets GIT_DIR, which would win over the directory that
// git starts in. The board looks all the time, and must not hold the index while the developer commits.
func gitEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	return append(env, "GIT_OPTIONAL_LOCKS=0")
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

// piped returns a node of a shell command that is a pipe.
func piped(n syntax.Node) (*syntax.BinaryCmd, bool) {
	pipe, ok := n.(*syntax.BinaryCmd)
	return pipe, ok && (pipe.Op == syntax.Pipe || pipe.Op == syntax.PipeAll)
}

// script runs a shell command in dir. It is written for sh, and runs with bash, so that a pipe fails with any of its
// commands. Once ctx ends, it kills all that the command started. The command does not learn which job it runs for,
// since a kiln that it starts, as in a test, would act on that job.
func script(ctx context.Context, dir, command string, out, failed io.Writer, env ...string) error {
	command, err := spare(command)
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "/bin/bash", "--posix", "-o", "pipefail", "-c", command)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, failed
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(hookVars, name) || name == "KILN" || strings.HasPrefix(name, "KILN_")
	})

	cmd.Env = append(cmd.Env, env...)
	cmd.SysProcAttr = &unix.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return unix.Kill(-cmd.Process.Pid, unix.SIGKILL) }
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, exec.ErrWaitDelay):
		return nil // the command passed, and left a program running
	}

	return err
}

// spare has each command that writes to a pipe do well where only SIGPIPE ended it, since the next command had read
// enough. With pipefail alone, `if git log | grep -q fix` would be false once grep finds its line early.
func spare(command string) (string, error) {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return "", fmt.Errorf("kiln cannot read the command: %w", err)
	}

	// The writer runs in a subshell of its own, where it reads the $? of before, and may set a trap. Its status is
	// 128+SIGPIPE where that ended it. A trap sees this even with set -e. The spaces keep (( from meaning arithmetic.
	const before = " (kiln=$?; trap '[ $? != 141 ] || exit 0' EXIT; ( (exit $kiln) && :; "
	const after = "); exit $?)"
	add := map[uint]string{}
	syntax.Walk(file, func(n syntax.Node) bool {
		if pipe, ok := piped(n); ok {
			from := pipe.X
			for left, ok := piped(from.Cmd); ok; left, ok = piped(from.Cmd) {
				from = left.Y
			}

			at := from.Pos().Offset()
			if command[at] == '!' {
				at++ // the parser counts it to the writer, and it is for the whole pipe
			}

			add[at] += before
			add[pipe.OpPos.Offset()] += after
		}

		return true
	})

	var text strings.Builder
	last := uint(0)
	for _, at := range slices.Sorted(maps.Keys(add)) {
		text.WriteString(command[last:at])
		text.WriteString(add[at])
		last = at
	}

	return text.String() + command[last:], nil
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
