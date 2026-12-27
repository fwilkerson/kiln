package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
)

// App is the name by which the board reports its status to Rex.
const App = "kiln"

// untitled is what Claude Code calls its tab before it knows what the session is about.
const untitled = "Claude Code"

// JobNow is a job with what its tab says at the moment.
type JobNow struct {
	Job

	Open bool
	Live rex.Status
	// Alone is true where no kiln looks by itself, so that a closed tab stays closed until the developer opens it.
	Alone bool
}

// MonitorNow is a monitor with how its last look ended.
type MonitorNow struct {
	Monitor

	Last Watch
	Next time.Time
	Off  bool
}

// Now is all there is to know of a repository at a moment.
type Now struct {
	At       time.Time
	Name     string
	Tip      string // main's tip: its short ID and its subject
	Jobs     []JobNow
	Monitors []MonitorNow
	// Tabs are the sessions that are no job, while they work or wait for the developer.
	Tabs []TabNow
	// Open are the tabs in which Claude Code runs, whatever it does there.
	Open []string
	// Specs are those in main that no job is for.
	Specs []string
	Log   []Event
	// Scheduled is whether launchd runs kiln tick.
	Scheduled bool
	// Wrong is what keeps kiln from working, such as a monitor it cannot read.
	Wrong error
}

// TabNow is a Claude Code session that works in this repository and is no job, since the developer started it. kiln
// passes on what the developer says to it, and does nothing else with it.
type TabNow struct {
	// Block is the session's tab, and names it to [Repo.Focus], [Repo.Press] and [Repo.Say].
	Block string
	// Name says what the session is about.
	Name string
	Live rex.Status
}

// Says is one line on what the job does, or what it waits for. It is Markdown, unless live is true. Then the program in
// the tab says it, and it is shown as it is.
func (j JobNow) Says() (words string, live bool) {
	first, _, _ := strings.Cut(strings.TrimSpace(j.Note), "\n")
	switch {
	case j.State == Working && !j.Open && j.Alone:
		return "its tab is closed. ⏎ goes on with it", false
	case j.State == Working && !j.Open:
		return "its tab is closed. kiln goes on with it at its next look", false
	case j.State == Working && j.Live.State == rex.Blocked:
		return doing(j.Live), true
	case j.State == Working && j.Waits():
		return cmp.Or(first, "its session stopped"), false
	case j.State == Working:
		return doing(j.Live), true
	case j.State == Landed && j.Spec:
		return fmt.Sprintf("landed as %.8s. Try it, then accept it or say what is wrong", j.Commit), false
	}

	return first, false
}

// Waits is whether the job waits for the developer.
func (j JobNow) Waits() bool {
	switch j.State {
	case Asks, Stuck, Ready:
		return true
	case Landed:
		return j.Spec
	case Working:
		// A session with a workflow at work has ended its own turn, and waits for nobody.
		still := slices.Contains([]string{rex.Idle, rex.Done, rex.Failed}, j.Live.State) && len(j.Live.Steps) == 0
		return !j.Open && j.Alone || j.Open && (j.Live.State == rex.Blocked || still)
	}

	return false
}

// Commit describes a commit: its message, and the files it changed.
func (r *Repo) Commit(ctx context.Context, commit string) (string, error) {
	return git(ctx, r.Top, "show", "--stat", "--format=%h %s%n%n%b", commit)
}

// Now looks at everything once. The jobs that wait for the developer come first, then the newest.
func (r *Repo) Now(ctx context.Context) (Now, error) {
	b, err := r.read()
	if err != nil {
		return Now{}, err
	}

	now := Now{At: time.Now(), Name: r.Name(), Scheduled: r.scheduled()}
	programs, err := rex.All(ctx)
	if err != nil {
		return Now{}, err // without it, each tab would seem to be closed
	}

	for _, p := range programs {
		if p.App == rex.ClaudeCode {
			now.Open = append(now.Open, p.Block)
		}
	}

	for _, j := range b.Jobs {
		live := JobNow{Job: *j, Alone: !now.Scheduled}
		at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == j.Block })
		if at >= 0 {
			live.Live, live.Open = programs[at].Status, true
			programs = slices.Delete(programs, at, at+1)
		}

		now.Jobs = append(now.Jobs, live)
	}

	now.Tabs = r.tabs(ctx, programs)

	slices.SortFunc(now.Jobs, func(a, b JobNow) int {
		if a.Waits() != b.Waits() {
			if a.Waits() {
				return -1
			}

			return 1
		}

		return cmp.Or(b.Started.Compare(a.Started), strings.Compare(a.ID, b.ID))
	})

	_, wrong := r.Config(ctx)
	all, err := r.Monitors(ctx)
	now.Wrong = errors.Join(wrong, err)
	for _, m := range all {
		last := *b.watch(m.Name)
		now.Monitors = append(now.Monitors, MonitorNow{Monitor: m, Last: last, Off: b.Off[m.Name],
			Next: last.At.Add(m.Every)})
	}

	if now.Specs, err = r.waiting(ctx, b); err != nil {
		return now, err
	}

	if now.Tip, err = git(ctx, r.Top, "log", "-1", "--format=%h %s", trunkRef); err != nil {
		return now, err
	}

	now.Log, err = r.Log()
	return now, err
}

// Screen returns what a job's tab shows, with its colors.
func (r *Repo) Screen(ctx context.Context, block string) (string, error) {
	return rex.Screen(ctx, block)
}

// Spec returns a spec as main holds it.
func (r *Repo) Spec(ctx context.Context, name string) (string, error) {
	return r.show(ctx, path.Join(specs, name+".md"))
}

// tabs picks the sessions of this repository that work or wait from the programs that are no job. Those that wait come
// first.
func (r *Repo) tabs(ctx context.Context, programs []rex.Program) []TabNow {
	var waits, works []TabNow
	for _, p := range programs {
		busy := p.State == rex.Blocked || p.State == rex.Working || len(p.Steps) > 0
		if p.App != rex.ClaudeCode || !busy || !r.holds(ctx, p.Dir) {
			continue
		}

		title := p.Title
		if title == untitled {
			title = ""
		}

		t := TabNow{Block: p.Block, Name: cmp.Or(title, p.Label, p.Session, untitled), Live: p.Status}
		if t.Waits() {
			waits = append(waits, t)
		} else {
			works = append(works, t)
		}
	}

	return append(waits, works...)
}

// waiting lists the specs in main that no job is for.
func (r *Repo) waiting(ctx context.Context, b *book) ([]string, error) {
	files, err := r.list(ctx, specs)
	var names []string
	for _, file := range files {
		if name, ok := strings.CutSuffix(path.Base(file), ".md"); ok && b.Jobs[name] == nil {
			names = append(names, name)
		}
	}

	return names, err
}

// Says is one line on what the session does or asks, as its program says it.
func (t TabNow) Says() string { return doing(t.Live) }

// Waits is whether the session waits for the developer.
func (t TabNow) Waits() bool { return t.Live.State == rex.Blocked }

// doing is one line on what a session does, or on what it asks.
func doing(s rex.Status) string {
	if s.State == rex.Blocked {
		return strings.TrimPrefix(s.Says, "answer: ")
	}

	for _, step := range slices.Backward(s.Steps) {
		if step != "" { // a step need not have a title
			return step
		}
	}

	return cmp.Or(s.Says, "at work")
}
