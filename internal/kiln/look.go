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
	"github.com/fwilkerson/kiln/internal/rex"
)

// App is the name by which the board reports its status to Rex.
const App = "kiln"

// untitled is what Claude Code calls its tab before it knows what the session is about.
const untitled = "Claude Code"

// kilns are the places of all that kiln reads from main.
var kilns = []string{settings, monitors, specs, agents, pluginDir}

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
	// Lacking are the files of kiln's that main does not hold as the main checkout does, so they do not count yet.
	Lacking []string
	Log     []Event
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

// lacked is what [Repo.lacking] found last, and what [Repo.stands] was then.
type lacked struct {
	sync.Mutex

	at    string
	files []string
}

// Says is one line on what the job does, or what it waits for. It is Markdown, unless live is true. Then the program in
// the tab says it, and it is shown as it is.
func (j JobNow) Says() (words string, live bool) {
	first, _, _ := strings.Cut(j.Report(), "\n")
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
	programs, err := r.rex.All(ctx)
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
	lacking, unseen := r.lacking(ctx)
	now.Lacking, now.Wrong = lacking, errors.Join(wrong, err, unseen)
	for _, m := range all {
		last := *b.watch(m.Name)
		now.Monitors = append(now.Monitors, MonitorNow{Monitor: m, Last: last, Off: b.Off[m.Name],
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

// Screen returns what a job's tab shows, with its colors.
func (r *Repo) Screen(ctx context.Context, block string) (string, error) {
	return r.rex.Screen(ctx, block)
}

// Spec returns a spec as main holds it.
func (r *Repo) Spec(ctx context.Context, name string) (string, error) {
	return r.show(ctx, path.Join(specs, name+".md"))
}

// changed names the files of kiln's that the main checkout changed, whether main took the change or not. left are those
// that are not committed, and ahead those that its branch committed since it left main.
func (r *Repo) changed(ctx context.Context) (left, ahead []string, err error) {
	out, err := git(ctx, r.Top, append([]string{"status", "--porcelain", "-z", "--no-renames", "--untracked-files=all",
		"--ignored", "--"}, kilns...)...)
	if err != nil {
		if in, _ := git(ctx, r.Top, "rev-parse", "--is-inside-work-tree"); in == "false" {
			return nil, nil, nil // a bare repository has no main checkout
		}

		return nil, nil, err
	}

	for entry := range strings.SplitSeq(out, "\x00") {
		if entry != "" && reads(entry[len("?? "):]) {
			left = append(left, entry[len("?? "):])
		}
	}

	base, err := git(ctx, r.Top, "merge-base", trunkRef, "HEAD")
	if err != nil {
		return left, nil, nil // the branch shares nothing with main, or has no commit yet
	}

	out, err = git(ctx, r.Top, append([]string{"diff-tree", "-r", "--name-only", "-z", "--no-renames", base, "HEAD",
		"--"}, kilns...)...)
	for file := range strings.SplitSeq(out, "\x00") {
		if reads(file) && !slices.Contains(left, file) {
			ahead = append(ahead, file)
		}
	}

	return left, ahead, err
}

// compare is lacking, as git tells it now.
func (r *Repo) compare(ctx context.Context) ([]string, error) {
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
	out, err := git(ctx, r.Top, append([]string{"ls-tree", "-r", "-z", commit, "--"}, kilns...)...)
	ids := map[string]string{}
	for entry := range strings.SplitSeq(out, "\x00") {
		about, file, _ := strings.Cut(entry, "\t")
		if fields := strings.Fields(about); len(fields) == 3 {
			ids[file] = fields[2]
		}
	}

	return ids, err
}

// lacking names each file that kiln reads from main, and that the main checkout changed to something else. The change
// may not be committed, or be on another branch, or git may ignore the file. The plugin counts as one file. kiln goes
// by main alone, so without this list nothing would say why a change does not count.
//
// git takes several processes to tell, so it does only where something changed since it last did.
func (r *Repo) lacking(ctx context.Context) ([]string, error) {
	last := &r.lacked
	last.Lock()
	defer last.Unlock()

	at, err := r.stands(ctx)
	if err != nil || at == last.at {
		return last.files, err
	}

	files, err := r.compare(ctx)
	if err == nil {
		last.at, last.files = at, files
	}

	return files, err
}

// stands sums up all that [Repo.compare] goes by: what main and the checkout's branch hold, git's index, and each file
// of kiln's in the checkout. The size of a file and the time of its last change stand for what it holds.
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

// reads is whether kiln reads a file from main, or a session does as a part of the plugin.
func reads(file string) bool {
	dir, name := path.Split(file)
	text := path.Ext(name) == ".md"
	switch {
	case dir == monitors+"/", dir == specs+"/", strings.HasPrefix(dir, agents+"/"):
		return text
	case strings.HasPrefix(dir, pluginDir+"/"):
		return !strings.HasPrefix(name, ".") // such as .DS_Store
	}

	return file == settings
}

// subject is the first paragraph of a commit's message, on one line. An empty line ends what git holds before it.
func subject(commit string) string {
	_, message, _ := strings.Cut(commit, "\n\n")
	first, _, _ := strings.Cut(strings.TrimSpace(message), "\n\n")
	return strings.ReplaceAll(first, "\n", " ")
}
