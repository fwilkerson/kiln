package board

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// The parts of the board, in order.
const (
	waiting = "WAITS ON YOU"
	working = "AT WORK"
	queued  = "WAITS FOR OTHERS"
	watches = "MONITORS"
	lacking = "NOT ON MAIN"
	drafts  = "SPECS TO BUILD"
	past    = "LATELY"
)

// sheet is a text that belongs to a row.
type sheet int

// The sheets are what a person can read of work that is ready. The diff is there too once it landed, and the source
// while the job is at work.
const (
	reportSheet sheet = iota
	diffSheet
	sourceSheet
)

// leaf is a sheet that a key opens.
type leaf struct {
	is        sheet
	key, name string
}

// row is a line of the board that can be selected. One of its last six fields is set.
type row struct {
	part string
	// key names the row from one look to the next.
	key string

	job     *kiln.JobNow
	tab     *kiln.TabNow
	monitor *kiln.MonitorNow
	file    string // one that main lacks
	spec    string
	event   *book.Event
}

// answerKey returns the key that answers a session's question where a person presses key on the board, or "" for none.
// A question may have several parts, and one that takes several choices has to be confirmed.
func (r row) answerKey(key string) string {
	kind := r.asks()
	switch {
	case kind != "" && len(key) == 1 && key >= "1" && key <= "9":
		return key
	case kind == rex.Question && (key == "left" || key == "right"):
		return key
	case kind == rex.Question && key == "c":
		return "enter"
	}

	return ""
}

// asks is the kind of question with numbered answers that the row's session shows, or "" for none.
func (r row) asks() string {
	live := r.live()
	if live.State == rex.Blocked && (live.Kind == rex.Question || live.Kind == rex.Permission) {
		return live.Kind
	}

	return ""
}

// atWork is whether the row is of a job that goes on without the developer. It shows what the job was given.
func (r row) atWork() bool { return r.job != nil && r.job.State == job.Working && !r.job.Waits() }

// changed is when the row's job last changed.
func (r row) changed() time.Time {
	if r.job == nil {
		return time.Time{}
	}

	return r.job.Changed
}

// detail is all there is to show of the row but its diff: what a tab of some columns and rows shows, and Markdown for
// anything else.
func (r row) detail(ctx context.Context, repo Repo, on sheet, columns, rows int) (string, error) {
	block := r.screen()
	switch {
	case r.atWork(), r.ready() && on == sourceSheet:
		return r.task(ctx, repo)
	case block != "":
		return repo.Screen(ctx, block, columns, rows)
	case r.ready():
		return outcomeOf(r.job.Event()).markdown(""), nil
	case r.job != nil && r.job.State == job.Queued:
		return r.order(ctx, repo)
	case r.job != nil && len(r.job.Earlier()) > 0:
		return r.job.Report() + "\n\n### WHAT ITS SESSION REPORTED BEFORE\n\n" + quoted(r.job.Earlier()), nil
	case r.job != nil:
		return r.job.Report(), nil
	case r.file != "":
		return "kiln goes by `main`, which does not hold this file as it is here: " + howToCount(r.file) + ".", nil
	case r.spec != "":
		spec, err := repo.Spec(ctx, r.spec)
		return plain.Visible(spec), err
	case r.event != nil && len(r.event.Commits) > 0:
		shown, err := repo.Commits(ctx, r.event.Commits)
		return outcomeOf(*r.event).markdown("---\n\n" + plain.Fence("text", shown)), err
	case r.event != nil:
		return outcomeOf(*r.event).markdown(""), nil
	}

	return about(r.monitor), nil
}

// has is whether the person can read a sheet of the row.
func (r row) has(s sheet) bool {
	return slices.ContainsFunc(r.sheets(), func(l leaf) bool { return l.is == s })
}

// live is what the row's session says, unless it is a job's that is not at work.
func (r row) live() rex.Status {
	switch {
	case r.tab != nil:
		return r.tab.Live
	case r.job != nil && r.job.State == job.Working:
		return r.job.Live
	}

	return rex.Status{}
}

// name is what a person calls the row.
func (r row) name() string {
	switch {
	case r.monitor != nil:
		return r.monitor.Name
	case r.file != "":
		return r.file
	case r.event != nil:
		return r.event.Job
	case r.job != nil:
		return r.job.ID
	case r.tab != nil:
		return r.tab.Name
	}

	return r.spec
}

// names are what a person can find the row by: its name and its kind.
func (r row) names() []string {
	switch {
	case r.job != nil:
		return []string{r.job.ID, r.job.From, r.job.Kind()}
	case r.event != nil:
		return []string{r.event.Job, r.event.From, r.event.Kind}
	case r.spec != "":
		return []string{r.spec, "spec"}
	}

	return []string{r.name()}
}

// order is what the row's job waits for before it starts, in Markdown, and what its session gets to do then.
func (r row) order(ctx context.Context, repo Repo) (string, error) {
	says, _ := r.job.Says()

	does, err := r.job.Prompt, error(nil)
	if r.job.Spec {
		does, err = repo.Spec(ctx, r.job.From)
	}

	return says + "\n\n---\n\n" + plain.Visible(does), err
}

// ready is whether the row is of work that lands once the developer accepts it.
func (r row) ready() bool { return r.job != nil && r.job.State == job.Ready }

// screen is the tab whose screen the row shows, or "". A job at work shows its task instead. One that ended its turn
// shows its report, where it has one.
func (r row) screen() string {
	switch {
	case r.tab != nil:
		return r.tab.Block
	case r.job != nil && r.job.Open && !r.atWork() && (r.job.State == job.Working || r.job.Report() == ""):
		return r.job.Block
	}

	return ""
}

// session is how the [Repo] and a person know the session of the row. id is "" where it has none. It is the tab of an
// open job, since a later job may have the same name.
func (r row) session() (id, name string) {
	switch {
	case r.tab != nil:
		return r.tab.Block, r.tab.Name
	case r.job != nil && r.job.Open:
		return r.job.Block, r.job.ID
	case r.job != nil:
		return r.job.ID, r.job.ID
	}

	return "", r.name()
}

// sheets are what a person can read of the row beside its report.
func (r row) sheets() []leaf {
	var all []leaf
	if r.whyNoDiff() == "" {
		all = append(all, leaf{diffSheet, "e", "diff"})
	}

	switch {
	case !r.ready() && !r.atWork():
	case r.job.Spec:
		all = append(all, leaf{sourceSheet, "s", "spec"})
	case r.job.Source != "":
		all = append(all, leaf{sourceSheet, "s", "bug"})
	case r.atWork():
		all = append(all, leaf{sourceSheet, "s", "task"})
	}

	return all
}

// task is what the row's job was given, in Markdown: the spec or the bug's report as its session last read it, or else
// what the check of its monitor found, and what the monitor asks for.
func (r row) task(ctx context.Context, repo Repo) (string, error) {
	if r.job.Source != "" {
		source, err := repo.Source(ctx, r.job.Facts)
		return plain.Visible(source), err
	}

	text := ""
	if r.job.Item != "" {
		text = "## What the check found\n\n" + plain.Fence("text", r.job.Item) + "\n\n"
	}

	return text + "## What the session was told\n\n" + plain.Visible(r.job.Prompt), nil
}

// about describes a monitor in Markdown.
func about(m *kiln.MonitorNow) string {
	facts := []string{"every " + shortDuration(m.Every)}
	if m.From != m.To {
		facts = append(facts, fmt.Sprintf("between %d:00 and %d:00", m.From, m.To))
	}

	if m.Agent != "" {
		facts = append(facts, "agent `"+m.Agent+"`")
	}

	if m.Lines {
		facts = append(facts,
			fmt.Sprintf("a session for each line that the check prints, at most %d at once", m.Sessions))
	}

	if m.Ask {
		facts = append(facts, "lands once you accept it")
	}

	text := plain.Fence("sh", m.Check) + "\n\n" + strings.Join(facts, " · ") + "\n\n"
	if m.Last.Note != "" {
		text += "## Last look\n\n" + plain.Fence("text", m.Last.Note) + "\n\n"
	}

	if len(m.Last.Dropped) > 0 {
		text += "## Left alone until you press r\n\n" + plain.Fence("text", strings.Join(m.Last.Dropped, "\n")) + "\n\n"
	}

	return text + "## What a session is told\n\n" + m.Prompt
}

// endKey is the key of a row on how a job ended. Each letter that the person types may list thousands of them, so it is
// cheap to make.
func endKey(e book.Event) string { return "past " + strconv.FormatInt(e.At.UnixNano(), 36) }

// gateSeconds returns how long the last gates that passed took, the newest last.
func gateSeconds(log []book.Event, most int) []float64 {
	var took []float64
	for _, e := range slices.Backward(log) {
		if e.What == book.Passed && len(took) < most {
			took = append(took, e.Seconds)
		}
	}

	slices.Reverse(took)

	return took
}

// howToCount says what to do so that kiln goes by a file which main lacks. A spec's session hears of a change only from
// kiln build.
func howToCount(file string) string {
	if spec, ok := strings.CutPrefix(file, settings.Specs+"/"); ok {
		return "kiln build " + strings.TrimSuffix(spec, ".md") + " commits it, and has it built"
	}

	return "commit it on main to have it count"
}

// lookResults returns how a monitor's last looks ended, the newest last.
func lookResults(log []book.Event, monitor string, most int) []string {
	var ends []string
	for _, e := range slices.Backward(log) {
		if e.Job == "" && e.From == monitor && len(ends) < most {
			ends = append(ends, e.What)
		}
	}

	slices.Reverse(ends)

	return ends
}

// rows is a row for each thing of a look but the past, which [model.listed] adds.
func rows(now kiln.Now) []row {
	var all, works, later []row

	add := func(waits bool, r row) {
		switch {
		case waits:
			r.part = waiting
			all = append(all, r)
		case r.job != nil && r.job.State == job.Queued:
			r.part = queued
			later = append(later, r)
		default:
			r.part = working
			works = append(works, r)
		}
	}

	for i := range now.Jobs {
		j := &now.Jobs[i]
		if j.Waits() || !j.Over() { // one that is over is among the past already
			add(j.Waits(), row{key: "job " + j.ID + " " + j.Started.String(), job: j})
		}
	}

	for i := range now.Tabs {
		t := &now.Tabs[i]
		add(t.Waits(), row{key: "tab " + t.Block, tab: t})
	}

	all = append(append(all, works...), later...)

	for i := range now.Monitors {
		all = append(all, row{part: watches, key: "monitor " + now.Monitors[i].Name, monitor: &now.Monitors[i]})
	}

	for _, file := range now.Lacking {
		all = append(all, row{part: lacking, key: "file " + file, file: file})
	}

	for _, s := range now.Specs {
		all = append(all, row{part: drafts, key: "spec " + s, spec: s})
	}

	return all
}

// shortDuration writes a time span in one unit, such as 5m.
func shortDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}

	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
