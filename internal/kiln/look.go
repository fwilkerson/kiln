package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/cost"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/monitor"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

const (
	// App is the name by which the board reports its status to Rex.
	App = "kiln"
	// steady is how long a session has to say the same before that counts, where it may pass by itself. A session is
	// idle for a moment as it starts, and between the end of a turn and the word that its review ended.
	steady = 5 * time.Second
)

// JobNow is a job with what its tab says at the moment.
type JobNow struct {
	job.Facts

	Open bool
	Live rex.Status
	// USD is what the job cost so far, in dollars, or 0 where that is not known. Run is what its session runs with.
	USD float64
	Run cost.Run
	// Halted is whether a job at work goes on only once the developer sees to it. Its session has stopped, or its tab
	// is closed and no kiln looks by itself.
	Halted bool
}

// MonitorNow is a monitor with how its last look ended.
type MonitorNow struct {
	settings.Monitor

	Last book.Watch
	// On is whether it looks by itself, and Next when it may do so next.
	On   bool
	Next time.Time
}

// Now is all there is to know of a repository at a moment.
type Now struct {
	At       time.Time
	Name     string
	Tip      string // main's tip: its short ID and its subject
	Jobs     []JobNow
	Monitors []MonitorNow
	// Tabs are the sessions that are no job, while they work or wait for the developer, and the coordinator for as long
	// as it is open.
	Tabs []TabNow
	// Open are the tabs in which Claude Code runs, whatever it does there.
	Open []string
	// Specs are those in main that no job is for.
	Specs []string
	// Lacking are the files of kiln's that main does not hold as the main checkout does, so they do not count yet.
	Lacking []string
	Log     []book.Event
	// Wrong is what the developer has to put right in kiln's settings, such as a monitor it cannot read.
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
	// Coordinates is whether it is the project's coordinator, which [Repo.Coordinate] started.
	Coordinates bool
}

// Event is what the job needs the developer for, as of now. Its What is "" where it needs nothing.
func (j JobNow) Event() book.Event {
	says, _ := j.Says()

	e := book.EventOf(&j.Facts, j.Needs(), says)
	if e.What == string(j.State) {
		e.Note = j.Note // the reports are apart
	}

	if e.What == string(j.State) || e.What == job.Stopped { // and not what its tab asks
		e.Outcome, e.JobTotalUSD, e.Run = j.Outcome(), j.USD, j.Run
		e.JobSeconds = j.Changed.Sub(j.Started).Seconds()
	}

	e.At = time.Now()

	return e
}

// Needs is [job.Facts.Needs] by what the job's tab says now. The board, what it tells Rex, each command and each
// monitor go by this.
func (j JobNow) Needs() string {
	tab := ""

	switch asks := j.Open && j.Live.State == rex.Blocked; {
	case asks && j.Live.Kind == rex.Question:
		tab = string(job.Asks)
	case asks:
		tab = job.Permission
	case j.Halted:
		tab = job.Stopped
	}

	return j.Facts.Needs(tab)
}

// Says is what the job does, or all of what it waits for. It is Markdown, unless live is true. Then the program in the
// tab says it, and it is shown as it is.
func (j JobNow) Says() (words string, live bool) {
	switch {
	case j.State == job.Queued:
		return whyQueued(&j.Facts), false
	case j.State == job.Working && j.Open && j.Live.State == rex.Blocked:
		return doing(j.Live), true
	case j.Landing():
		return "its work is landing", false
	case j.State == job.Working && j.Note == job.SaidMore:
		// The person's words ended the landing of accepted work, and the session is still at them. Whatever gives the
		// job another note ends this.
		return job.SaidMore, false
	case j.Unsaid != nil && (j.Halted || !j.Open):
		return "kiln is about to tell its session why its work was refused", false
	case j.State == job.Working && !j.Open && j.Halted:
		return "its tab is closed. ⏎ on the board goes on with it", false
	case j.State == job.Working && j.tabIsOpening():
		return "its tab opens", false
	case j.State == job.Working && !j.Open:
		return "its tab is closed. kiln goes on with it at its next look", false
	case j.State == job.Working && j.Waits():
		return cmp.Or(j.Report(), "its session stopped"), false
	case j.State == job.Working:
		return doing(j.Live), true
	}

	return j.Report(), false
}

// Waits is whether the job waits for the developer.
func (j JobNow) Waits() bool { return j.Needs() != "" }

// Commits describes commits: the message of each, and the files it changed.
func (r *Repo) Commits(ctx context.Context, commits []string) (string, error) {
	return r.git.Describe(ctx, commits)
}

// Now looks at everything once. The jobs that wait for the developer come first, then the newest.
func (r *Repo) Now(ctx context.Context) (Now, error) {
	programs, err := r.rex.All(ctx)
	if err != nil {
		return Now{}, err // without it, each tab would seem to be closed
	}

	// The book comes after Rex, so that it holds why a tab closed.
	b, err := r.book.Read()
	if err != nil {
		return Now{}, err
	}

	now := Now{At: time.Now(), Name: r.name()}
	scheduled := r.scheduled(ctx, b)

	for _, p := range programs {
		if p.App == claude.App {
			now.Open = append(now.Open, p.Block)
		}
	}

	now.Jobs, programs = jobsNow(b, programs, func() bool { return !scheduled })
	now.Tabs = r.tabs(ctx, b, programs)

	c, wrong := r.configToWork(ctx)

	var old error
	if wrong == nil {
		old = r.outdated(ctx)
	}

	all, err := r.Monitors(ctx)
	lacking, unseen := r.filesMainLacks(ctx)
	now.Lacking, now.Wrong = lacking, errors.Join(wrong, err, unseen, old, c.CheckAsk(ctx, r.git))

	for _, m := range all {
		last := *b.Watch(m.Name)
		now.Monitors = append(now.Monitors, MonitorNow{Monitor: m, Last: last, On: scheduled && b.On[m.Name],
			Next: monitor.Next(m, now.At, last, jobsOf(m.Name, now.Jobs))})
	}

	if now.Specs, err = r.specsWithoutJob(ctx, b); err != nil {
		return now, err
	}

	tip, err := r.git.MainTip(ctx)
	if err != nil {
		return now, err
	}

	subject, err := r.git.Subject(ctx, tip)
	if err != nil {
		return now, err
	}

	now.Tip = fmt.Sprintf("%.8s %s", tip, subject)

	now.Log, err = r.book.Log()

	return now, err
}

// Spec returns a spec as main holds it.
func (r *Repo) Spec(ctx context.Context, name string) (string, error) {
	return r.git.MainFile(ctx, path.Join(settings.Specs, name+".md"))
}

// Idle is whether the session neither works nor asks anything.
func (t TabNow) Idle() bool {
	return t.Live.State != rex.Blocked && t.Live.State != rex.Working && len(t.Live.Steps) == 0
}

// Says is one line on what the session does or asks, as its program says it.
func (t TabNow) Says() string {
	switch {
	case t.Coordinates && t.Idle():
		return "coordinates, and is idle"
	case t.Coordinates:
		return "coordinates: " + doing(t.Live)
	}

	return doing(t.Live)
}

// Waits is whether the session waits for the developer.
func (t TabNow) Waits() bool { return t.Live.State == rex.Blocked }

// kilnPaths are the places of all that kiln reads from main.
var kilnPaths = []string{settings.File, settings.Monitors, settings.Specs, agents, pluginDir}

// isHalted is whether a job at work goes on only once the developer sees to it. alone is whether no kiln looks by
// itself.
func (j JobNow) isHalted(alone func() bool) bool {
	switch {
	case j.State != job.Working || j.tabIsOpening():
		return false
	case !j.Open:
		return alone()
	case len(j.Live.Steps) > 0:
		return false // it has ended its own turn, and a workflow of its own is at work
	}

	// A job that was just put back to work has a session that is yet to hear so.
	return slices.Contains([]string{rex.Idle, rex.Done, rex.Failed}, j.Live.State) &&
		min(time.Since(j.Live.Since), time.Since(j.Changed)) >= steady
}

// tabIsOpening is whether the job's tab is missing only because it is just being opened, or opened after Rex was asked.
// That holds for a short time, since a kiln that was killed there never opens it.
func (j JobNow) tabIsOpening() bool {
	limit := steady
	if j.Block == "" {
		limit = lingerTime
	}

	return !j.Open && time.Since(j.Changed) < limit
}

// filesMainLacks names each file of kiln's that the main checkout changed, where main does not have that change. The
// plugin counts as one file. kiln goes by main alone, so without this list nothing would say why a change does not
// count.
func (r *Repo) filesMainLacks(ctx context.Context) ([]string, error) {
	lacks, err := r.git.MainLacks(ctx, isKilnFile, kilnPaths...)

	var files []string

	for _, file := range lacks {
		if strings.HasPrefix(file, pluginDir+"/") {
			file = pluginDir
		}

		files = append(files, file)
	}

	slices.Sort(files)

	return slices.Compact(files), err
}

// jobs is each job as it is now, with what its tab says. It asks Rex only where a job is at work in a tab. Where Rex
// does not answer, blind says why, and the jobs at work say nothing of what they need.
func (r *Repo) jobs(ctx context.Context) (jobs []JobNow, blind, err error) {
	b, err := r.book.Read()
	if err != nil {
		return nil, nil, err
	}

	var programs []rex.Program

	for _, j := range b.Jobs() {
		if j.State == job.Working && j.Block != "" {
			programs, blind = r.rex.All(ctx)
			break
		}
	}

	// As in [Repo.Now], the book is no older than what Rex says.
	if b, err = r.book.Read(); err != nil {
		return nil, blind, err
	}

	jobs, _ = jobsNow(b, programs, sync.OnceValue(func() bool { return blind == nil && !r.scheduled(ctx, b) }))

	return jobs, blind, nil
}

// specsWithoutJob lists the specs in main that no job is for.
func (r *Repo) specsWithoutJob(ctx context.Context, b *book.Book) ([]string, error) {
	files, err := r.git.MainFiles(ctx, settings.Specs)

	var names []string

	for _, file := range files {
		name, ok := strings.CutSuffix(path.Base(file), ".md")
		if _, err := b.Job(name); ok && err != nil {
			names = append(names, name)
		}
	}

	return names, err
}

// tabs picks the sessions of this repository that work or wait from the programs that are no job, and the coordinator.
// Those that wait come first.
func (r *Repo) tabs(ctx context.Context, b *book.Book, programs []rex.Program) []TabNow {
	var waits, works []TabNow

	for _, p := range programs {
		t := TabNow{Block: p.Block, Live: p.Status, Coordinates: r.coordinates(b, p)}
		if p.App != claude.App || !t.Coordinates && (t.Idle() || !r.git.HasFolder(ctx, p.Dir)) {
			continue
		}

		title := p.Title
		if title == claude.Untitled {
			title = ""
		}

		t.Name = cmp.Or(title, p.Label, p.Session, claude.Untitled)
		if t.Coordinates {
			t.Name = r.coordinatorName()
		}

		if t.Waits() {
			waits = append(waits, t)
		} else {
			works = append(works, t)
		}
	}

	return append(waits, works...)
}

// doing is one line on what a session does, or on what it asks.
func doing(s rex.Status) string {
	if s.State == rex.Blocked {
		return claude.Asked(s.Says)
	}

	for _, step := range slices.Backward(s.Steps) {
		if step != "" { // a step need not have a title
			return step
		}
	}

	return cmp.Or(s.Says, "at work")
}

// isKilnFile is whether kiln reads a file from main, or a session does as a part of the plugin.
func isKilnFile(file string) bool {
	dir, name := path.Split(file)
	text := path.Ext(name) == ".md"

	switch {
	case dir == settings.Monitors+"/", dir == settings.Specs+"/", strings.HasPrefix(dir, agents+"/"):
		return text
	case strings.HasPrefix(dir, pluginDir+"/"):
		return file == stamp || !strings.HasPrefix(name, ".") // such as .DS_Store
	}

	return file == settings.File
}

// jobsNow is each job with what its tab says, and the programs that are no job's. Those that wait for the developer
// come first, then the newest. alone is whether no kiln looks by itself, which costs a process to find out.
func jobsNow(b *book.Book, programs []rex.Program, alone func() bool) (jobs []JobNow, others []rex.Program) {
	for _, j := range b.Jobs() {
		live := JobNow{Facts: j, USD: b.JobCost(j.ID).USD(), Run: b.JobCost(j.ID).LastRun()}
		at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == live.Block && !p.Restored })
		if at >= 0 {
			live.Live, live.Open = programs[at].Status, true
			programs = slices.Delete(programs, at, at+1)
		}

		live.Halted = live.isHalted(alone)
		jobs = append(jobs, live)
	}

	slices.SortFunc(jobs, func(a, b JobNow) int {
		if a.Waits() != b.Waits() {
			if a.Waits() {
				return -1
			}

			return 1
		}

		return cmp.Or(b.Started.Compare(a.Started), strings.Compare(a.ID, b.ID))
	})

	return jobs, programs
}
