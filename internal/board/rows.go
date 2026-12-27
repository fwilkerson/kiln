package board

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// history is how many of the things that landed or were dropped the board lists.
const history = 30

// The parts of the board, in order.
const (
	waiting = "WAITS ON YOU"
	working = "AT WORK"
	watches = "MONITORS"
	lacking = "NOT ON MAIN"
	drafts  = "SPECS TO BUILD"
	past    = "LATELY"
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
	event   *kiln.Event
}

// sheet is a text that belongs to a row.
type sheet int

// The sheets are what a person can read of work that is ready.
const (
	reportSheet sheet = iota
	diffSheet
	sourceSheet
)

// answers returns the key that answers a session's question where a person presses key on the board, or "" for none. A
// question may have several parts, and one that takes several choices has to be confirmed.
func (r row) answers(key string) string {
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

// changed is when the row's job last changed.
func (r row) changed() time.Time {
	if r.job == nil {
		return time.Time{}
	}

	return r.job.Changed
}

// detail is all there is to show of the row: what a tab shows, and Markdown for anything else.
func (r row) detail(ctx context.Context, repo Repo, on sheet) (string, error) {
	block := r.screen()
	switch {
	case r.ready() && on == diffSheet:
		diff, err := repo.Diff(ctx, r.job.Job)
		return kiln.Fence("diff", diff), err
	case r.ready() && on == sourceSheet:
		return repo.Source(ctx, r.job.Job)
	case block != "":
		return repo.Screen(ctx, block)
	case r.job != nil:
		return r.job.Report(), nil
	case r.file != "":
		return "kiln goes by `main`, which does not hold this file as it is here: " + uncounted(r.file) + ".", nil
	case r.spec != "":
		return repo.Spec(ctx, r.spec)
	case r.event != nil && len(r.event.Commits) > 0:
		shown, err := repo.Commits(ctx, r.event.Commits)
		return r.event.Note + "\n\n---\n\n" + kiln.Fence("text", shown), err
	case r.event != nil:
		return r.event.Note, nil
	}

	return about(r.monitor), nil
}

// live is what the row's session says, unless it is a job's that is not at work.
func (r row) live() rex.Status {
	switch {
	case r.tab != nil:
		return r.tab.Live
	case r.job != nil && r.job.State == kiln.Working:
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

// ready is whether the row is of work that lands once the developer accepts it.
func (r row) ready() bool { return r.job != nil && r.job.State == kiln.Ready }

// screen is the tab whose screen the row shows, or "". A job that stopped shows its report instead, where it has one.
func (r row) screen() string {
	switch {
	case r.tab != nil:
		return r.tab.Block
	case r.job != nil && r.job.Open && (r.job.State == kiln.Working || r.job.Report() == ""):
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
	if !r.ready() {
		return nil
	}

	all := []leaf{{diffSheet, "d", "diff"}}
	switch {
	case r.job.Spec:
		all = append(all, leaf{sourceSheet, "s", "spec"})
	case r.job.Source() != "":
		all = append(all, leaf{sourceSheet, "s", "bug"})
	}

	return all
}

// about describes a monitor in Markdown.
func about(m *kiln.MonitorNow) string {
	facts := []string{"every " + brief(m.Every)}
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

	text := kiln.Fence("sh", m.Check) + "\n\n" + strings.Join(facts, " · ") + "\n\n"
	if m.Last.Note != "" {
		text += "## Last look\n\n" + kiln.Fence("text", m.Last.Note) + "\n\n"
	}

	if len(m.Last.Dropped) > 0 {
		text += "## Left alone until you press r\n\n" + kiln.Fence("text", strings.Join(m.Last.Dropped, "\n")) + "\n\n"
	}

	return text + "## What a session is told\n\n" + m.Prompt
}

// brief writes a time span in one unit, such as 5m.
func brief(d time.Duration) string {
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

// gates returns how long the last gates that passed took, the newest last.
func gates(log []kiln.Event, most int) []float64 {
	var took []float64
	for _, e := range slices.Backward(log) {
		if e.What == kiln.Passed && len(took) < most {
			took = append(took, e.Seconds)
		}
	}

	slices.Reverse(took)
	return took
}

// looks returns how a monitor's last looks ended, the newest last.
func looks(log []kiln.Event, monitor string, most int) []string {
	var ends []string
	for _, e := range slices.Backward(log) {
		if e.Job == "" && e.From == monitor && len(ends) < most {
			ends = append(ends, e.What)
		}
	}

	slices.Reverse(ends)
	return ends
}

// over returns how the last jobs ended, the newest first: the last landing of each, or else that it was dropped or
// done.
func over(log []kiln.Event) []*kiln.Event {
	var ends []*kiln.Event
	// known holds the end of each job whose start is still to come, since a later job may have the same ID.
	known := map[string]*kiln.Event{}
	for i := len(log) - 1; i >= 0; i-- {
		e := &log[i]
		switch e.What {
		case kiln.Started:
			delete(known, e.Job)
		case string(kiln.Landed), string(kiln.Done), kiln.Dropped:
			switch last := known[e.Job]; {
			case last == nil:
				known[e.Job] = e
				ends = append(ends, e)
			case last.What != string(kiln.Landed) && e.What == string(kiln.Landed):
				known[e.Job] = e
				ends[slices.Index(ends, last)] = e
			}
		}
	}

	return ends[:min(len(ends), history)]
}

func rows(now kiln.Now) []row {
	var all, works []row
	add := func(waits bool, r row) {
		if waits {
			r.part = waiting
			all = append(all, r)
		} else {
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

	all = append(all, works...)

	for i := range now.Monitors {
		all = append(all, row{part: watches, key: "monitor " + now.Monitors[i].Name, monitor: &now.Monitors[i]})
	}

	for _, file := range now.Lacking {
		all = append(all, row{part: lacking, key: "file " + file, file: file})
	}

	for _, s := range now.Specs {
		all = append(all, row{part: drafts, key: "spec " + s, spec: s})
	}

	for _, e := range over(now.Log) {
		all = append(all, row{part: past, key: "past " + e.At.String(), event: e})
	}

	return all
}

// uncounted says what has a file count that main lacks. A spec's session hears of a change only from kiln build.
func uncounted(file string) string {
	if spec, ok := strings.CutPrefix(file, ".kiln/specs/"); ok {
		return "kiln build " + strings.TrimSuffix(spec, ".md") + " commits it, and has it built"
	}

	return "commit it on main to have it count"
}
