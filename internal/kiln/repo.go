// Package kiln is what one can ask of kiln, with about a method for each command. It starts Claude Code sessions that
// build specs and fix what monitors find, and has their work land on main.
//
// A session works in a tab of the terminal Rex, in a worktree of its own, and kiln leaves the work to it. What must
// not depend on a model's word, kiln does itself, each time the session ends its turn. The package landing takes the
// work from there to main, and its page says what has to hold before main moves. It returns what the session has to do,
// and this package tells it.
//
// Claude Code runs [Repo.Hook] at that moment, since kiln's plugin holds a Stop hook. The session still has all it
// learned, so it takes up a failure where it stands. It asks the developer in its own tab, and waits there. A review
// that the session starts before its work is committed is refused at once, by a PreToolUse hook. While the session has
// yet to hear from an agent or a workflow of its own, such as that review, its turn is not over. The session's worktree
// and branch stay as the session left them, also once its work landed. What it changes after that is what lands next.
//
//	repo, err := kiln.Open(ctx, ".")
//	job, err := repo.Build(ctx, "checkout", kiln.Order{}) // a session starts on .kiln/specs/checkout.md
//	err = repo.Tick(ctx) // each monitor that is due looks for work, and sessions start on it
//
// The methods of [Repo], by who has a use for them:
//
//	the developer      Build, Accept, Drop and Say, for a job. Focus shows its tab. Press and Reply answer what the
//	                   board shows of it
//	                   Run has a monitor look now, and On and Off say which ones look by themselves. RunOne starts a
//	                   session on one item that a monitor finds
//	                   Build and RunOne take an Order: which jobs have to land first, and an effort
//	                   Init and Add write what a project needs, and ToCommit is the command that takes it to main
//	the board          Now is all there is to know at a moment. Screen, Diff, DiffOnMain, Source, Spec,
//	                   StatusLine and Commits show one thing in full
//	who types a name   CanBuild, CanAccept and the like say which ones a command can take now
//	                   Coordinate takes them to the session with which they decide what to build
//	who follows a job  Wait and Events tell what becomes of it, and Job and Tree where it is
//	a session          Hook hears what it does, and Done ends a job that has nothing to land. HookCoordinator and
//	                   News are for the coordinator. The function StatusLine hears what either costs, and
//	                   what the status line of a job says
//	kiln by itself     Tick does what is due. Follow, Land and Settle go on with a job, also after a kill.
//	                   StartQueued starts one whose turn has come. KeepNews holds news that is
//	                   too long to tell the coordinator
//
// This package also writes the first message of each session. What a session hears later of its work, landing writes.
// When a monitor is due, and which of its finds get a session, the package monitor says.
//
// [Repo.Wait], [Repo.Events] and the board go by [JobNow.Needs] and [book.Ends], so all tell the same. A job that needs
// the developer takes none of its monitor's sessions.
//
// What becomes of a job's accept, its landing and its reviews as something happens to it, the package job decides. All
// other code only says what happened.
//
// Work that waits for the developer lands by [Repo.Accept], in a process that outlives the board.
//
// The package book holds what kiln keeps from one run to the next. A kiln that is killed leaves at worst a job whose
// tab is open or closed. Its Lands says what was on its way to main, its Unsaid what its session has yet to hear, and
// its State whether the developer dropped it. The next [Repo.Tick], or look of the board, goes on from there. So does
// whoever waits for a job, with what is to land or to be heard.
package kiln

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/landing"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Repo is a git repository that kiln works in.
type Repo struct {
	// Top is the top directory of the repository's main checkout.
	Top string
	// Waits is told what a call waits for, where another kiln may be at that for an hour. It may be nil.
	Waits func(what string)

	self string // the version of this kiln
	// env is the environment of this kiln and of those that it starts. Each test has its own, to run beside the others.
	env  environ
	book *book.Store
	// The board looks each second for as long as it is open, so what a look reads comes from git's objects and Rex's
	// server, and starts no process.
	git *git.Repo
	rex *rex.Server
	// landing is the way of a job's work to main.
	landing *landing.Way
	// endTime is how long [Repo.closedByHand] waits before each of its looks at Rex, whose server may end a moment
	// after the tab. A test shortens it.
	endTime time.Duration
	// detached counts the processes of [Repo.detach] that still run.
	detached sync.WaitGroup
}

// Monitors is each monitor at main's tip that kiln can read, beside an error for the rest.
func (r *Repo) Monitors(ctx context.Context) ([]settings.Monitor, error) {
	return settings.ReadMonitors(ctx, r.git)
}

// Find finds the repository that holds dir, which may be in one of its worktrees. kiln may not be able to work there,
// which only [Repo.Off] does without.
func Find(ctx context.Context, dir string) (*Repo, error) {
	g, err := git.Find(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("kiln works in a git repository, and found none: %w", err)
	}

	r := &Repo{Top: g.Top, self: Version(), env: os.Environ(), endTime: 500 * time.Millisecond, git: g,
		rex: rex.NewServer()}
	r.book = book.New(filepath.Join(g.Dir, "kiln"), func(what string) {
		if r.Waits != nil { // which a caller sets later
			r.Waits(what)
		}
	})
	r.landing = landing.New(g, r.book)

	return r, nil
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

	return r, r.book.MakeDir()
}

// agents holds the developer's own agents.
const agents = claude.Agents

// environ is an environment, as [os.Environ] returns it.
type environ []string

// configToWork is what .kiln/kiln.json holds at main's tip. Unlike [settings.ReadConfig], it fails too where main lacks
// kiln's plugin, since a session's worktree holds only what main does, and no session works without the plugin.
func (r *Repo) configToWork(ctx context.Context) (settings.Config, error) {
	c, err := settings.ReadConfig(ctx, r.git)
	if err != nil {
		return settings.Config{}, err
	}

	if there, err := r.git.MainHolds(ctx, pluginDir); err != nil {
		return settings.Config{}, err
	} else if !there {
		return settings.Config{}, fmt.Errorf("main holds no %s. Run kiln init, and commit it on main: %s", pluginDir,
			r.ToCommit(pluginDir))
	}

	return c, nil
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

// name is the repository's name.
func (r *Repo) name() string { return filepath.Base(r.Top) }

// get is what a variable holds, or "". Of two with one name, the last counts, as it does for a program that starts.
func (e environ) get(name string) string {
	for _, v := range slices.Backward(e) {
		if value, ok := strings.CutPrefix(v, name+"="); ok {
			return value
		}
	}

	return ""
}
