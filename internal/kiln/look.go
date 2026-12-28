package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fwilkerson/kiln/internal/ask"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	// App is the name by which the board reports its status to Rex.
	App = "kiln"
	// steady is how long a session has to say the same before that counts, where it may pass by itself. A session is
	// idle for a moment as it starts, and between the end of a turn and the word that its review ended.
	steady = 5 * time.Second
)

// kilns are the places of all that kiln reads from main.
var kilns = []string{settings, monitors, specs, agents, pluginDir}

// JobNow is a job with what its tab says at the moment.
type JobNow struct {
	Job

	Open bool
	Live rex.Status
	// Still is whether a job at work goes on only once the developer sees to it. Its session has stopped, or its tab is
	// closed and no kiln looks by itself.
	Still bool
}

// MonitorNow is a monitor with how its last look ended.
type MonitorNow struct {
	Monitor

	Last Watch
	// On is whether it looks by itself, and Next when, if it has looked before.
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
	// Tabs are the sessions that are no job, while they work or wait for the developer.
	Tabs []TabNow
	// Open are the tabs in which Claude Code runs, whatever it does there.
	Open []string
	// Specs are those in main that no job is for.
	Specs []string
	// Lacking are the files of kiln's that main does not hold as the main checkout does, so they do not count yet.
	Lacking []string
	Log     []Event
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
}

// lacked is what [Repo.kilnFilesChangedButNotOnMain] found last, and what [Repo.stands] was then.
type lacked struct {
	sync.Mutex

	at    string
	files []string
}

// Needs is what the job needs the developer for: [Asks], [Stuck], [Ready], [Permission] or [Stopped]. It is "" for a
// job that waits for nobody. The board, what it tells Rex, each command and each monitor go by this.
func (j JobNow) Needs() string {
	asks := j.Open && j.Live.State == rex.Blocked
	switch {
	case !j.landing() && (j.State == Asks || j.State == Stuck || j.State == Ready):
		return string(j.State)
	case !j.landing() && j.State != Working:
		return ""
	case asks && j.Live.Kind == rex.Question:
		return string(Asks)
	case asks:
		return Permission
	case !j.landing() && j.Still:
		return Stopped
	}

	return ""
}

// Says is what the job does, or all of what it waits for. It is Markdown, unless live is true. Then the program in the
// tab says it, and it is shown as it is.
func (j JobNow) Says() (words string, live bool) {
	switch {
	case j.State == Working && j.Open && j.Live.State == rex.Blocked:
		return doing(j.Live), true
	case j.landing():
		return "its work is landing", false
	case j.State == Working && j.Note == saidMore:
		// The person's words ended the landing of accepted work, and the session is still at them. Whatever gives the
		// job another note ends this.
		return saidMore, false
	case j.State == Working && !j.Open && j.Still:
		return "its tab is closed. ⏎ on the board goes on with it", false
	case j.State == Working && j.opens():
		return "its tab opens", false
	case j.State == Working && !j.Open:
		return "its tab is closed. kiln goes on with it at its next look", false
	case j.State == Working && j.Waits():
		return cmp.Or(j.Report(), "its session stopped"), false
	case j.State == Working:
		return doing(j.Live), true
	}

	return j.Report(), false
}

// Waits is whether the job waits for the developer.
func (j JobNow) Waits() bool { return j.Needs() != "" }

// opens is whether the job has no tab since one is about to open, or did after Rex was asked. A kiln that was killed
// there never opens it.
func (j JobNow) opens() bool {
	limit := steady
	if j.Block == "" {
		limit = settles
	}

	return !j.Open && time.Since(j.Changed) < limit
}

// still is the job's Still. alone is whether no kiln looks by itself.
func (j JobNow) still(alone func() bool) bool {
	switch {
	case j.State != Working || j.opens():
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

// Commits describes commits: the message of each, and the files it changed.
func (r *Repo) Commits(ctx context.Context, commits []string) (string, error) {
	return git(ctx, r.Top, append([]string{"show", "--stat", wholeModules, "--format=%h %s%n%n%b"}, commits...)...)
}

// Now looks at everything once. The jobs that wait for the developer come first, then the newest.
func (r *Repo) Now(ctx context.Context) (Now, error) {
	programs, err := r.rex.All(ctx)
	if err != nil {
		return Now{}, err // without it, each tab would seem to be closed
	}

	// The book comes after Rex, so that it holds why a tab closed.
	b, err := r.read()
	if err != nil {
		return Now{}, err
	}

	now := Now{At: time.Now(), Name: r.Name()}
	scheduled := r.scheduled(ctx, b)

	for _, p := range programs {
		if p.App == claude.App {
			now.Open = append(now.Open, p.Block)
		}
	}

	now.Jobs, programs = b.now(programs, func() bool { return !scheduled })
	now.Tabs = r.tabs(ctx, programs)

	c, wrong := r.Config(ctx)

	var old error
	if wrong == nil {
		old = r.outdated(ctx)
	}

	all, err := r.Monitors(ctx)
	lacking, unseen := r.kilnFilesChangedButNotOnMain(ctx)
	now.Lacking, now.Wrong = lacking, errors.Join(wrong, err, unseen, old, r.idle(ctx, c))

	for _, m := range all {
		last := *b.watch(m.Name)
		now.Monitors = append(now.Monitors, MonitorNow{Monitor: m, Last: last, On: scheduled && b.On[m.Name],
			Next: last.At.Add(m.Every)})
	}

	if now.Specs, err = r.waiting(ctx, b); err != nil {
		return now, err
	}

	id, commit, err := r.object(ctx, trunkRef)
	if err != nil {
		return now, err
	}

	now.Tip = fmt.Sprintf("%.8s %s", id, subject(string(commit)))

	now.Log, err = r.Log()

	return now, err
}

// Screen returns what a job's tab shows, with its colors, once the tab has the room that there is to show it in.
func (r *Repo) Screen(ctx context.Context, block string, columns, rows int) (string, error) {
	_ = r.rex.Fit(ctx, block, columns, rows) // without the room, the tab can still be read
	return r.rex.Screen(ctx, block)
}

// Spec returns a spec as main holds it.
func (r *Repo) Spec(ctx context.Context, name string) (string, error) {
	return r.show(ctx, path.Join(specs, name+".md"))
}

// changed names the files of kiln's that the main checkout changed, whether main took the change or not. left are those
// that are not committed, and ahead those that its branch committed since it left main.
func (r *Repo) changed(ctx context.Context) (left, ahead []string, err error) {
	entries, err := gitList(ctx, r.Top, []string{"status", "--porcelain", "--no-renames", "--untracked-files=all",
		"--ignored"}, kilns...)
	if err != nil {
		return nil, nil, err
	}

	for _, entry := range entries {
		if file := entry[len("?? "):]; reads(file) {
			left = append(left, file)
		}
	}

	base, err := git(ctx, r.Top, "merge-base", trunkRef, "HEAD")
	if err != nil {
		return left, nil, nil // the branch shares nothing with main, or has no commit yet
	}

	files, err := gitList(ctx, r.Top, changes(base, "HEAD", "--name-only", "--no-renames"), kilns...)
	for _, file := range files {
		if reads(file) && !slices.Contains(left, file) {
			ahead = append(ahead, file)
		}
	}

	return left, ahead, err
}

// computeKilnFilesChangedButNotOnMain names the files that kiln reads from the branch main, such as its settings and
// specs, and that the developer's checkout changed to something else. Such a change does not count yet. It may be
// uncommitted, or committed on the branch that is checked out. A change to the plugin gives only the plugin's folder.
// Each call runs several processes of git, so call [Repo.kilnFilesChangedButNotOnMain], which gives the last answer
// again while nothing changed.
func (r *Repo) computeKilnFilesChangedButNotOnMain(ctx context.Context) ([]string, error) {
	left, ahead, err := r.changed(ctx)
	if err != nil || len(left)+len(ahead) == 0 {
		return nil, err
	}

	held, err := r.held(ctx, trunkRef)
	if err != nil {
		return nil, err
	}

	here := map[string]string{}
	if len(ahead) > 0 {
		if here, err = r.held(ctx, "HEAD"); err != nil {
			return nil, err
		}
	}

	for _, file := range left {
		here[file] = "" // it is deleted, unless it is there
		if is, err := os.Stat(filepath.Join(r.Top, file)); err == nil && is.Mode().IsRegular() {
			if here[file], err = git(ctx, r.Top, "hash-object", "--", file); err != nil {
				return nil, err
			}
		}
	}

	var files []string

	for _, file := range slices.Concat(left, ahead) {
		if here[file] == held[file] {
			continue // main has the change too
		}

		if strings.HasPrefix(file, pluginDir+"/") {
			file = pluginDir
		}

		files = append(files, file)
	}

	slices.Sort(files)

	return slices.Compact(files), nil
}

// held maps each file of kiln's to git's ID of what a commit holds of it.
func (r *Repo) held(ctx context.Context, commit string) (map[string]string, error) {
	entries, err := gitList(ctx, r.Top, []string{"ls-tree", "-r", commit}, kilns...)
	ids := map[string]string{}

	for _, entry := range entries {
		about, file, _ := strings.Cut(entry, "\t")
		if fields := strings.Fields(about); len(fields) == 3 {
			ids[file] = fields[2]
		}
	}

	return ids, err
}

// jobs is each job as it is now, with what its tab says. It asks Rex only where a job is at work in a tab. Where Rex
// does not answer, blind says why, and the jobs at work say nothing of what they need.
func (r *Repo) jobs(ctx context.Context) (jobs []JobNow, blind, err error) {
	b, err := r.read()
	if err != nil {
		return nil, nil, err
	}

	var programs []rex.Program

	for _, j := range b.Jobs {
		if j.State == Working && j.Block != "" {
			programs, blind = r.rex.All(ctx)
			break
		}
	}

	// As in [Repo.Now], the book is no older than what Rex says.
	if b, err = r.read(); err != nil {
		return nil, blind, err
	}

	jobs, _ = b.now(programs, sync.OnceValue(func() bool { return blind == nil && !r.scheduled(ctx, b) }))

	return jobs, blind, nil
}

// kilnFilesChangedButNotOnMain names each file that kiln reads from main, and that the main checkout changed to
// something else. The change may not be committed, or be on another branch, or git may ignore the file. The plugin
// counts as one file. kiln goes by main alone, so without this list nothing would say why a change does not count.
//
// git takes several processes to tell, so it does only where something changed since it last did.
func (r *Repo) kilnFilesChangedButNotOnMain(ctx context.Context) ([]string, error) {
	last := &r.lacked
	last.Lock()
	defer last.Unlock()

	at, err := r.stands(ctx)
	if err != nil || at == last.at {
		return last.files, err
	}

	files, err := r.computeKilnFilesChangedButNotOnMain(ctx)
	if err == nil {
		last.at, last.files = at, files
	}

	return files, err
}

// stands sums up all that [Repo.computeKilnFilesChangedButNotOnMain] goes by: what main and the checkout's branch hold,
// git's index, and each file of kiln's in the checkout. The size of a file and the time of its last change stand for
// what it holds.
func (r *Repo) stands(ctx context.Context) (string, error) {
	var at strings.Builder

	for _, name := range []string{trunkRef, "HEAD"} {
		id, _, err := r.object(ctx, name)
		if err != nil && !errors.Is(err, ask.ErrMissing) { // a new branch has no commit yet
			return "", err
		}

		fmt.Fprintln(&at, id)
	}

	add := func(file string, _ fs.DirEntry, _ error) error {
		// A folder changes with what is in it. A file that is gone is no longer among those here.
		if is, err := os.Stat(file); err == nil && !is.IsDir() {
			fmt.Fprintln(&at, file, is.Mode(), is.Size(), is.ModTime().UnixNano())
		}

		return nil
	}

	for _, place := range append([]string{".git/index"}, kilns...) {
		_ = filepath.WalkDir(filepath.Join(r.Top, place), add) // which add never ends
	}

	return at.String(), nil
}

// tabs picks the sessions of this repository that work or wait from the programs that are no job. Those that wait come
// first.
func (r *Repo) tabs(ctx context.Context, programs []rex.Program) []TabNow {
	var waits, works []TabNow

	for _, p := range programs {
		busy := p.State == rex.Blocked || p.State == rex.Working || len(p.Steps) > 0
		if p.App != claude.App || !busy || !r.holds(ctx, p.Dir) {
			continue
		}

		title := p.Title
		if title == claude.Untitled {
			title = ""
		}

		t := TabNow{Block: p.Block, Name: cmp.Or(title, p.Label, p.Session, claude.Untitled), Live: p.Status}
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

// now is each job with what its tab says, and the programs that are no job's. Those that wait for the developer come
// first, then the newest. alone is whether no kiln looks by itself, which costs a process to find out.
func (b *book) now(programs []rex.Program, alone func() bool) (jobs []JobNow, others []rex.Program) {
	for _, j := range b.Jobs {
		live := JobNow{Job: *j}
		at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == j.Block })
		if at >= 0 {
			live.Live, live.Open = programs[at].Status, true
			programs = slices.Delete(programs, at, at+1)
		}

		live.Still = live.still(alone)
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

// reads is whether kiln reads a file from main, or a session does as a part of the plugin.
func reads(file string) bool {
	dir, name := path.Split(file)
	text := path.Ext(name) == ".md"

	switch {
	case dir == monitors+"/", dir == specs+"/", strings.HasPrefix(dir, agents+"/"):
		return text
	case strings.HasPrefix(dir, pluginDir+"/"):
		return file == stamp || !strings.HasPrefix(name, ".") // such as .DS_Store
	}

	return file == settings
}

// subject is the first paragraph of a commit's message, on one line. An empty line ends what git holds before it.
func subject(commit string) string {
	_, message, _ := strings.Cut(commit, "\n\n")
	first, _, _ := strings.Cut(strings.TrimSpace(message), "\n\n")

	return strings.ReplaceAll(first, "\n", " ")
}
