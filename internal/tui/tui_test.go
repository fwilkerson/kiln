package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/claude"
)

// TestTrend holds the home screen's trend: the last 10 builds that ended, beside the 10 before them. Each number is
// the median of the builds that know it, above a bar for each build. A number worse than before is red, and a better
// one green.
func TestTrend(t *testing.T) {
	now := time.Now()
	ended := func(costs ...float64) []*Build {
		var builds []*Build
		for _, c := range costs {
			cost := &c
			if c < 0 {
				cost = nil
			}

			at := now.Add(time.Duration(len(builds)-100) * time.Hour)
			builds = append(builds, &Build{Spec: "x", Started: at, Size: 2, Outcome: "landed", Ended: Landed, Steps: []Step{
				&Run{Role: "build", Why: "first run", Start: at, End: at.Add(time.Minute),
					Totals: claude.Totals{CostUSD: cost}},
			}, Took: new(time.Minute), Cost: cost, Failed: new(0), Rounds: new(0)})
		}

		return builds
	}

	running := &Build{Spec: "x", Started: now, Size: 2, Steps: []Step{&Run{Role: "build", Start: now, To: -1}}}
	for _, tc := range []struct {
		name   string
		builds []*Build
		// w is the terminal's width, or 140.
		w int
		// rows is a pattern the trend's rows for cost match. median is a text that starts with its median, or "".
		rows, median string
		color        color.Color
	}{
		{"the window holds the last 10 that ended, beside the 10 before them",
			ended(9, 9, 9, 9, 9, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1), 0,
			`last 10 builds .* the 10 before .*\n.*││cost .*\n.*││\$1\.00 ▼ was \$3\.00 .*\n.*\n.*││█ █ █ █ █ █ █ █ █ █ .*\n` +
				`.*││newest \$1\.00 .*\n.*││range \$1\.00–\$1\.00 `, "▼ was $3.00", dark.passed.GetForeground()},
		{"fewer than 10 before the window are named, and each measure's tile gives both medians",
			worse(2, ended(5, 5, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1)), 120,
			`last 10 builds · median of each, and how it moved from the 2 before.*\n` +
				`.*│cost +minutes +failed calls +rounds +size, tests +│\n` +
				`.*│\$1\.00 ▼ was \$5\.00 +1 same +0 ▼ was 1 +0 ▼ was 2 +2 same +│`, "▼ was $5.00",
			dark.passed.GetForeground()},
		{"a build that has not ended is outside it", append(ended(1, 2, 4), running), 0,
			`last 3 builds .*\n.*││cost .*\n.*││\$2\.00 .*\n.*││ {8}███ .*\n.*││▄▄▄ ███ ███ .*\n.*││newest \$4\.00 .*\n` +
				`.*││range \$1\.00–\$4\.00 .*\n.*│╰`, "", nil},
		{"a build whose number is unknown is left out of its median, and draws a dot", ended(1, -1, 3), 0,
			`││cost 2/3 known .*\n.*││\$2\.00 .*\n.*\n.*││▅▅▅ ··· ███ `, "2/3 known", dark.dim.GetForeground()},
		{"a worse number is red", ended(1, 1, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2), 0,
			`││\$2\.00 ▲ was \$1\.00 `, "▲ was $1.00", dark.failed.GetForeground()},
		{"a trend too narrow for its tiles is a table with no bars", ended(1, 1), 74,
			`│cost +\$1\.00 +│\n.*│minutes `, "", nil},
		{"an 80-column terminal shows both medians",
			ended(3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1), 80,
			`│cost +\$1\.00 ▼ was \$3\.00 *│`, "▼ was $3.00", dark.passed.GetForeground()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := source{specs: []Spec{{Name: "x", State: UAT, Builds: tc.builds}}}
			m := drive(t, src, "", sized(cmp.Or(tc.w, 140), 30))
			if !regexp.MustCompile(tc.rows).MatchString(screenOf(m)) {
				t.Errorf("no rows match\n%s\non the screen\n%s", tc.rows, screenOf(m))
			}

			if tc.median == "" {
				return
			}

			if got := colorOf(t, m, tc.median); !sameColor(got, tc.color) {
				t.Errorf("the median is drawn in %v, want %v", got, tc.color)
			}
		})
	}
}

// worse gives the first n builds a failed call and 2 rounds, and answers the builds.
func worse(n int, builds []*Build) []*Build {
	for _, b := range builds[:n] {
		b.Failed, b.Rounds = new(1), new(2)
	}

	return builds
}

// TestMonitors holds that home lists the monitors beside the specs, each with its last run's result. Selected, a
// monitor shows when it last ran and runs next, and its summary. Its fixes open as a spec's builds do.
func TestMonitors(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	fix := &Build{Spec: "deps", Started: now.Add(-time.Hour), Outcome: "stopped", Ended: Stopped, Fix: true, Steps: []Step{
		&Gate{Start: now.Add(-time.Hour), End: now.Add(-time.Hour)},
	}}
	src := source{specs: []Spec{{Name: "x", State: UAT}}, monitors: []Spec{
		{Name: "deps", State: Stopped, Builds: []*Build{fix}, Monitor: &Monitor{Result: "stopped",
			Summary: "3 modules to update", Last: now.Add(-time.Hour), Next: now.Add(22 * time.Hour)}},
		{Name: "docs", State: Waits, Monitor: &Monitor{Result: "held: waiting on the developer"}},
		{Name: "vulns", State: NeverRun, Monitor: &Monitor{Due: true}},
		{Name: "lint", State: Healthy, Monitor: &Monitor{Result: "healthy", Last: now.Add(-25 * time.Hour),
			Skipped: now.Add(-time.Hour), SkippedWhy: "with no connection", Due: true}},
		{Name: "code-health", State: Healthy, Monitor: &Monitor{Result: "healthy", Last: now.Add(-25 * time.Hour),
			Skipped: now.Add(-time.Hour), SkippedWhy: "with no connection", Due: true}},
	}}
	// At 80 columns, the specs panel is a third of the width, and each monitor's name still shows.
	m := drive(t, src, "", sized(80, 30))
	shows(t, m, `│◆ x +UAT *│`, `│✗ deps +stopped *│`, `│◆ docs +waits *│`, `│◌ vulns +never run *│`)

	// A monitor that waits on the developer is marked as a spec that waits is. A stopped fix is marked as a stopped
	// spec is.
	marks := map[string]color.Color{"◆ docs": dark.you.GetForeground(), "✗ deps": dark.failed.GetForeground()}
	for text, want := range marks {
		if got := colorOf(t, m, text); !sameColor(got, want) {
			t.Errorf("%q is drawn in %v, want %v", text, got, want)
		}
	}

	m = drive(t, src, "deps", sized(140, 30))
	last := now.Add(-time.Hour).Local().Format("Jan 02 15:04")
	shows(t, m, `fixes of deps · stopped · ran `+last+` · next `, `│3 modules to update *│`, `#1 +✗ stopped`)

	// A monitor that never ran says so once.
	shows(t, drive(t, src, "vulns", sized(140, 30)), `fixes of vulns · never ran · due`)

	// A skip with no connection shows between when the monitor last ran and when it runs next.
	shows(t, drive(t, src, "lint", sized(140, 30)), `fixes of lint · healthy · ran `+
		now.Add(-25*time.Hour).Local().Format("Jan 02 15:04")+` · skipped `+last+` with no connection · due`)

	// A narrower title drops the skip's reason first, and still says when the monitor runs.
	shows(t, drive(t, src, "lint", sized(100, 30)), `fixes of lint · healthy · ran `+
		now.Add(-25*time.Hour).Local().Format("Jan 02 15:04")+` · skipped `+last+` · due`)

	// The narrowest title drops the skip too, and still says when the monitor runs.
	shows(t, drive(t, src, "code-health", sized(72, 30)), `fixes of code-health · due`)

	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: tea.KeyTab},
		tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.top().kind != buildScreen || m.top().spec != "deps" {
		t.Errorf("enter on a fix opens screen %v of %q, want its build:\n%s", m.top().kind, m.top().spec, screenOf(m))
	}
}

// TestMonitorOff holds how the view shows a monitor that the developer turned off, with kiln monitor off. Its row
// keeps its state's word, is drawn dim, and ends off. Selected, its title ends off in place of when it runs next,
// however narrow.
func TestMonitorOff(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	src := source{monitors: []Spec{{Name: "night", State: Healthy, Monitor: &Monitor{Result: "healthy",
		Last: now.Add(-time.Hour), Next: now.Add(time.Hour), Off: true}}}}
	m := drive(t, src, "", sized(80, 30))
	shows(t, m, `│✓ night +healthy off *│`)
	if got := colorOf(t, m, "✓ night"); !sameColor(got, dark.dim.GetForeground()) {
		t.Errorf("the row of a monitor that is off is drawn in %v, want dim", got)
	}

	ran := now.Add(-time.Hour).Local().Format("Jan 02 15:04")
	shows(t, drive(t, src, "night", sized(140, 30)), `fixes of night · healthy · ran `+ran+` · off`)
	shows(t, drive(t, src, "night", sized(60, 30)), `fixes of night · off`)
}

// TestMonitorsPanel holds that the monitors have a panel of their own, below the specs. The specs' side lists and
// trends spec builds alone. The monitors' side lists and trends fixes alone, with no tests or rounds.
func TestMonitorsPanel(t *testing.T) {
	now := time.Now()
	ended := func(spec string, fix bool, size int, cost float64) *Build {
		return &Build{Spec: spec, Started: now.Add(-time.Hour), Outcome: "landed", Ended: Landed, Fix: fix, Size: size,
			Steps: []Step{&Run{Role: "build", Why: "first run", Start: now.Add(-time.Hour), End: now,
				Totals: claude.Totals{CostUSD: &cost}}}}
	}

	src := source{specs: []Spec{{Name: "x", State: Accepted, Builds: []*Build{ended("x", false, 3, 2)}}},
		monitors: []Spec{{Name: "deps", State: Healthy, Builds: []*Build{ended("deps", true, 0, 0.5)},
			Monitor: &Monitor{Result: "healthy"}}}}
	m := drive(t, src, "", sized(140, 30))
	shows(t, m, `╭ monitors ─+╮`, `│≡ all monitors *│`, `╭ recent builds `, `last 1 build · `, `size, tests`,
		` x +✓ landed +3 tests `)
	if regexp.MustCompile(` deps +✓ landed`).MatchString(screenOf(m)) {
		t.Errorf("the specs' side lists a fix:\n%s", screenOf(m))
	}

	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyTab})
	shows(t, m, `╭ recent fixes `, `last 1 fix · `, ` deps +✓ landed `)
	for _, gone := range []string{` x +✓ landed`, `size, tests`, `rounds`, `0 tests`} {
		if regexp.MustCompile(gone).MatchString(screenOf(m)) {
			t.Errorf("the monitors' side shows %s:\n%s", gone, screenOf(m))
		}
	}
}

// TestMonitorSummaryLines holds that each line of a monitor's summary has a row, up to three, above its builds. A
// cut summary ends in "…".
func TestMonitorSummaryLines(t *testing.T) {
	now := time.Now()
	fix := &Build{Spec: "deps", Started: now.Add(-time.Hour), Outcome: "stopped", Ended: Stopped, Fix: true}
	src := source{monitors: []Spec{{Name: "deps", State: Stopped, Builds: []*Build{fix}, Monitor: &Monitor{
		Result: "stopped", Summary: "the session failed:\nAPI Error: 529 overloaded\nthird\nfourth"}}}}
	m := drive(t, src, "deps", sized(140, 30))
	shows(t, m, `│the session failed: *│\n.*│API Error: 529 overloaded *│\n.*│third … *│\n.*│ *started `,
		`#1 +✗ stopped`)
	if strings.Contains(screenOf(m), "fourth") {
		t.Errorf("the screen shows a summary's fourth line:\n%s", screenOf(m))
	}

	// A panel of three rows keeps one for a build, and marks the summary's cut.
	src.monitors[0].Builds = []*Build{fix, fix, fix, fix}
	m = drive(t, src, "deps", sized(100, 14))
	shows(t, m, `│the session failed: *│\n.*│API Error: 529 overloaded … *│\n.*│.*#\d +✗ stopped`)
}

// shows checks that m's screen matches each pattern.
func shows(t *testing.T, m model, patterns ...string) {
	t.Helper()
	for _, want := range patterns {
		if !regexp.MustCompile(want).MatchString(screenOf(m)) {
			t.Errorf("the screen shows no %s:\n%s", want, screenOf(m))
		}
	}
}

// TestMonitorNamedAsSpec holds that the model tells a monitor from a spec of the same name. A refresh keeps the
// monitor selected. Its running fix shows the monitor's state, and Enter, Enter opens the fix's run.
func TestMonitorNamedAsSpec(t *testing.T) {
	now := time.Now()
	build := &Build{Spec: "deps", Started: now.Add(-2 * time.Hour), Outcome: "accepted", Ended: Accepted, Steps: []Step{
		&Run{Role: "build", Session: "build", Start: now.Add(-2 * time.Hour), End: now.Add(-time.Hour)},
	}}
	fix := &Build{Spec: "deps", Started: now.Add(-time.Minute), Fix: true, Steps: []Step{
		&Run{Role: "fix", Session: "fix", Start: now.Add(-time.Minute), To: -1},
	}}
	src := source{specs: []Spec{{Name: "deps", State: Accepted, Builds: []*Build{build}}}, monitors: []Spec{
		{Name: "deps", State: Running, Builds: []*Build{fix}, Monitor: &Monitor{Result: "running"}},
	}, calls: map[string]claude.Recounted{"build": {Answer: "the build's answer"}, "fix": {Answer: "the fix's answer"}}}
	m := drive(t, src, "", sized(140, 30), tea.KeyPressMsg{Code: tea.KeyTab}, press('j'), tick{})
	shows(t, m, `╭ fixes of deps · `, `#1 +▶ running `)

	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if b := m.build(m.top().buildRef); m.top().kind != buildScreen || b != fix {
		t.Errorf("enter on the monitor opens screen %v of build %v, want its fix:\n%s", m.top().kind, b, screenOf(m))
	}

	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	shows(t, m, `the fix's answer`)
}

// TestRoundsUnknown holds that a build whose rounds kiln could not add up is left out of the trend's median. The
// builds panel shows its rounds as unknown, never as 0.
func TestRoundsUnknown(t *testing.T) {
	now := time.Now()
	b := &Build{Spec: "x", Started: now, Outcome: "landed", Ended: Landed, Steps: []Step{&Run{Role: "build", Start: now, End: now}},
		Took: new(time.Duration(0)), Failed: new(0)}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}}
	tiles := `││cost 0/1 known +minutes +failed calls +rounds 0/1 known +size, tests *│\n.*││— +0 +0 +— +0 *│`
	if m := drive(t, src, "", sized(140, 30)); !regexp.MustCompile(tiles).MatchString(screenOf(m)) {
		t.Errorf("the trend counts the rounds:\n%s", screenOf(m))
	}

	if m := drive(t, src, "x", sized(140, 30)); !regexp.MustCompile(`#1 +✓ landed .* 0 +\? +│`).MatchString(
		screenOf(m)) {
		t.Errorf("the builds panel shows the rounds:\n%s", screenOf(m))
	}
}

// TestRunningUnknown holds that each screen marks the unknown numbers of a run in progress with a question mark.
// No screen says "unknown". The run's screen lists its calls newest first.
func TestRunningUnknown(t *testing.T) {
	now := time.Now()
	r := &Run{Role: "build", Session: "s", Why: "first run", Start: now.Add(-time.Minute), To: -1}
	b := &Build{Spec: "x", Started: r.Start, Size: 1, Rounds: new(0), Steps: []Step{r}}
	calls := claude.Recounted{Written: now, Actions: []claude.Action{
		{At: now, Tool: "Bash", Input: "echo the first call"}, {At: now, Tool: "Bash", Input: "echo the second call"},
		{At: now, Tool: "Bash", Input: "touch waiting", Open: true}}}
	src := source{specs: []Spec{{Name: "x", State: Running, Builds: []*Build{b}}},
		calls: map[string]claude.Recounted{"s": calls}}
	screens := []struct {
		keys  []tea.Msg
		shows []string
	}{
		{nil, []string{`▶ x · build role · first run · running`,
			`(?m)\w{3} \d\d \d\d:\d\d x +▶ running +1 test +\d+[sm] +\? +\? +\? +0 +│$`}},
		{[]tea.Msg{press('j')}, []string{`builds of x · approved once`,
			`(?m) #1 +▶ running +1 test +\d+[sm] +\? +\? +\? +0 +│$`}},
		{[]tea.Msg{press('j'), press(tea.KeyEnter)}, []string{
			`(?m)^time \?: .* · cost \? · \? turns · \? failed, \? refused *$`,
			`(?m)^1 +build +first run +▶ \S+ +\? +\? +\? `}},
		{[]tea.Msg{press('j'), press(tea.KeyEnter), press(tea.KeyEnter)}, []string{
			`(?m)^▶ running .* · turns \? · cost \? *$`,
			`\n\n▶ \d\d:\d\d:\d\d Bash +touch waiting .*running *\n  \d\d:\d\d:\d\d Bash +echo the second call .*\n` +
				`  \d\d:\d\d:\d\d Bash +echo the first call `}},
	}
	for _, s := range screens {
		m := drive(t, src, "", append([]tea.Msg{sized(120, 30)}, s.keys...)...)
		shows(t, m, s.shows...)
		if strings.Contains(screenOf(m), "unknown") {
			t.Errorf("the screen says unknown:\n%s", screenOf(m))
		}
	}
}

// TestHomeWheel holds that the wheel on home scrolls the pane under the pointer, which then takes the keys. A
// sideways notch, which a trackpad's swipe sends too, moves no selection.
func TestHomeWheel(t *testing.T) {
	now := time.Now().Truncate(time.Hour)
	var builds []*Build
	for i := range 14 {
		at := now.Add(time.Duration(i-20) * time.Hour)
		builds = append(builds, &Build{Spec: "x", Started: at, Outcome: "landed", Ended: Landed, Steps: []Step{
			&Run{Role: "build", Why: "first run", Start: at, End: at.Add(time.Minute)},
		}})
	}

	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: builds}, {Name: "y", State: Queued}}}
	m := drive(t, src, "", sized(120, 24))
	newest := builds[13].Started.Local().Format("Jan 02 15:04")
	x, y := locate(t, m, newest)
	for range 12 {
		m = send(m, func() tea.Msg { return tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown} })
	}

	if strings.Contains(screenOf(m), newest) {
		t.Errorf("the wheel did not scroll the recent builds:\n%s", screenOf(m))
	}

	sel := m.sel[recentPane]
	m = sendAll(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelLeft},
		tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelRight})
	if m.sel[recentPane] != sel {
		t.Errorf("a sideways notch moved the recent builds' selection from %d to %d", sel, m.sel[recentPane])
	}

	if m.focus != recentPane || m.sel[specsPane] != 0 {
		t.Errorf("the wheel moved pane %d, and the specs' selection to %d", m.focus, m.sel[specsPane])
	}
}

// TestBuildMouse holds that a click on a row of the builds panel opens that build. On its screen, the wheel scrolls
// the view down to the failed calls by cause, and back up. A sideways notch leaves the view where it is.
func TestBuildMouse(t *testing.T) {
	now := time.Now()
	var steps []Step
	for i := range 6 {
		steps = append(steps, &Run{Role: "build", Session: "s", Why: "first run", Start: now, End: now,
			Totals: claude.Totals{Failed: []claude.Failure{{Tool: "Read", Cause: fmt.Sprint("cause ", i)}}}},
			&Gate{Start: now, End: now})
	}

	b := &Build{Spec: "x", Started: now, Outcome: "landed", Ended: Landed, Steps: steps}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}}
	m := drive(t, src, "x", sized(100, 14))
	x, y := locate(t, m, "✓ landed")
	m = sendAll(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	first := regexp.MustCompile(`(?m)^1 +build +first run `)
	switch shown := screenOf(m); {
	case !strings.Contains(shown, "x · build 1 · "), !first.MatchString(shown), strings.Contains(shown, "by cause"):
		t.Fatalf("a click on the build did not open it at its first run:\n%s", shown)
	}

	wheel := func(b tea.MouseButton) tea.Msg { return tea.MouseWheelMsg{X: 10, Y: 8, Button: b} }
	m = sendAll(m, wheel(tea.MouseWheelDown), wheel(tea.MouseWheelDown), wheel(tea.MouseWheelDown),
		wheel(tea.MouseWheelDown))
	switch shown := screenOf(m); {
	case !strings.Contains(shown, "x · build 1 · "), first.MatchString(shown), !strings.Contains(shown, "by cause"):
		t.Errorf("the wheel did not scroll the build down to its causes:\n%s", shown)
	}

	down := screenOf(m)
	if m = sendAll(m, wheel(tea.MouseWheelLeft), wheel(tea.MouseWheelRight)); screenOf(m) != down {
		t.Errorf("a sideways notch moved the build's view:\n%s", screenOf(m))
	}

	m = sendAll(m, wheel(tea.MouseWheelUp), wheel(tea.MouseWheelUp), wheel(tea.MouseWheelUp), wheel(tea.MouseWheelUp))
	if shown := screenOf(m); !first.MatchString(shown) {
		t.Errorf("the wheel did not scroll the build back up:\n%s", shown)
	}
}

// TestRunScreen holds how a run's screen shows where it stands, and its calls.
func TestRunScreen(t *testing.T) {
	now := time.Now()
	call := claude.Action{At: now.Add(-time.Minute), Tool: "Bash", Input: "go test ./...", Open: true}
	for _, tc := range []struct {
		name string
		run  Run
		// written is how long ago the session last wrote.
		written time.Duration
		calls   []claude.Action
		// shows is a text on screen, and color the color it starts in.
		shows string
		color color.Color
	}{
		{"an open call in a running run runs", Run{To: -1}, time.Second, []claude.Action{call},
			"▶ " + call.At.Local().Format("15:04:05") + " Bash", dark.agent.GetForeground()},
		{"an open call in an ended run was cut off", Run{End: now}, time.Second, []claude.Action{call}, "cut off",
			dark.failed.GetForeground()},
		{"a run whose kiln fire is gone shows it", Run{Lost: true}, time.Second, []claude.Action{call},
			"! kiln stopped mid-run", dark.kiln.GetForeground()},
		{"idle past a minute with no call open is marked", Run{To: -1}, 2 * time.Minute, nil, "idle 2:00",
			dark.you.GetForeground()},
		{"idle in a call is not", Run{To: -1}, 2 * time.Minute, []claude.Action{call}, "idle 2:00", nil},
		{"a refusal is red", Run{End: now}, time.Second, []claude.Action{{At: now, Tool: "Write", Input: "specs/x.md",
			Failed: true, Refused: true, Cause: "no"}}, "refused: no", dark.failed.GetForeground()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.run
			r.Role, r.Session, r.Why, r.Start = "build", "s", "first run", now.Add(-3*time.Minute)
			b := &Build{Spec: "x", Started: r.Start, Steps: []Step{&r}}
			src := source{specs: []Spec{{Name: "x", State: Running, Builds: []*Build{b}}},
				calls: map[string]claude.Recounted{"s": {Written: now.Add(-tc.written), Actions: tc.calls}}}
			m := drive(t, src, "x", sized(100, 20), press(tea.KeyEnter), press(tea.KeyEnter))
			if got := colorOf(t, m, tc.shows); !sameColor(got, tc.color) {
				t.Errorf("%q is drawn in %v, want %v:\n%s", tc.shows, got, tc.color, screenOf(m))
			}
		})
	}
}

// TestGateMarks holds that a gate is marked by whether it went as kiln wanted. A proof, the gate of a verify
// session's tests alone, must fail.
func TestGateMarks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		gate  Gate
		shows string
		color color.Color
	}{
		{"a gate that passed", Gate{Passed: true}, "✓ passed", dark.passed.GetForeground()},
		{"a gate that failed", Gate{}, "✗ failed", dark.failed.GetForeground()},
		{"a proof that failed", Gate{MustFail: true}, "✓ failed · proof",
			dark.passed.GetForeground()},
		{"a proof that passed", Gate{Passed: true, MustFail: true}, "✗ passed · proof",
			dark.failed.GetForeground()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			g := tc.gate
			g.Start, g.End = now.Add(-time.Minute), now
			b := &Build{Spec: "x", Started: g.Start, Steps: []Step{&g}}
			src := source{specs: []Spec{{Name: "x", State: Running, Builds: []*Build{b}}}}
			m := drive(t, src, "x", sized(100, 20), press(tea.KeyEnter))
			if got := colorOf(t, m, tc.shows); !sameColor(got, tc.color) {
				t.Errorf("%q is drawn in %v, want %v:\n%s", tc.shows, got, tc.color, screenOf(m))
			}
		})
	}
}

// TestBuildRuns holds a build's screen. Its title names the approval, the tests and the outcome. It shows each run in
// order, with the role of the run and the reason the run started. Each run also shows the time, turns, cost and failed
// calls of the run. Below an audit's run, a red row names each path the audit changed in the build's tree. Each gate
// shows between the runs, and a last row says how the build ended.
func TestBuildRuns(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	run := func(role, why string, turns int, cost float64, failed int) *Run {
		r := &Run{Role: role, Session: role, Why: why, Start: at, End: at.Add(time.Minute),
			Totals: claude.Totals{Turns: &turns, CostUSD: &cost, Failed: make([]claude.Failure, failed)}}
		at = at.Add(2 * time.Minute)
		return r
	}

	gate := func(passed, landing bool) *Gate {
		return &Gate{Start: at, End: at.Add(time.Second), Passed: passed, Landing: landing}
	}

	audit := run("audit", "audit, try 1", 1, 0.75, 0)
	audit.Changed = []string{"shot.png"}
	b := &Build{Spec: "x", Approved: "0123456789abcdef", Size: 1, Started: at, Outcome: "landed", Ended: Landed,
		Steps: []Step{
			run("build", "first run", 2, 0.50, 1), gate(false, false), run("build", "round 1 of 1", 1, 0.25, 0),
			gate(true, false), audit, run("build", "audit's findings", 1, 0.25, 0), gate(true, false),
			gate(true, true)}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}}
	m := drive(t, src, "x", sized(120, 30), press(tea.KeyEnter))
	shows(t, m,
		`(?m)^x · build 1 · approved at 0123456789ab · 1 test · ✓ landed *$`, `(?m)^ +run +took +turns +cost +failed`,
		`(?m)^1 +build +first run +\S+ +2 +\$0\.50 +1 .*\n +gate +✗ failed +\S+\n2 +build +round 1 of 1 +\S+ +1 +`+
			`\$0\.25 +0 .*\n +gate +✓ passed +\S+\n3 +audit +audit, try 1 +\S+ +1 +\$0\.75 +0 .*\n +✗ changed the `+
			`tree: shot\.png *\n4 +build +audit's findings +\S+ +1 +\$0\.25 +0 .*\n +gate +✓ passed +\S+\n +gate +`+
			`✓ passed · landing +\S+\n +✓ landed *$`)
	if got := colorOf(t, m, "✗ changed the tree"); !sameColor(got, dark.failed.GetForeground()) {
		t.Errorf("the audit's changed tree is drawn in %v, want red:\n%s", got, screenOf(m))
	}
}

// TestRefusedCause holds that a build's screen lists a refused call among its failed calls by cause, in red.
func TestRefusedCause(t *testing.T) {
	now := time.Now()
	r := &Run{Role: "build", Session: "s", Why: "first run", Start: now, End: now, Totals: claude.Totals{
		Failed: []claude.Failure{{Tool: "Write", Input: ".kiln/specs/x.md", Cause: "no", Refused: true}}}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{{Spec: "x", Started: now, Steps: []Step{r}}}}}}
	m := drive(t, src, "x", sized(120, 30), press(tea.KeyEnter))
	shows(t, m, `(?m)^✗ +1 +refused: no +Write \.kiln/specs/x\.md`)
	if got := colorOf(t, m, "✗   1  refused: no"); !sameColor(got, dark.failed.GetForeground()) {
		t.Errorf("the refused call's cause is drawn in %v, want red:\n%s", got, screenOf(m))
	}
}

// TestSpecText holds that s opens the spec as its build's approval held it. It does so from a run as from a build.
// Its title names the commit of the approval, and says when amendments follow the spec.
func TestSpecText(t *testing.T) {
	now := time.Now()
	const approved = "0123456789abcdef"
	for name, tc := range map[string]struct {
		amendments string
		keys       []tea.Msg
		title      string
	}{
		"from a build": {keys: []tea.Msg{press(tea.KeyEnter), press('s')}, title: "x · as approved at 0123456789ab"},
		"from a run": {keys: []tea.Msg{press(tea.KeyEnter), press(tea.KeyEnter), press('s')},
			title: "x · as approved at 0123456789ab"},
		"amended": {amendments: "# Amendments", keys: []tea.Msg{press(tea.KeyEnter), press('s')},
			title: "x · as approved at 0123456789ab, with its amendments"},
	} {
		t.Run(name, func(t *testing.T) {
			b := &Build{Spec: "x", Started: now, Approved: approved, Amendments: tc.amendments,
				Steps: []Step{&Run{Role: "build", Session: "s", Start: now, End: now}}}
			src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}},
				text: "# Spec\n\nThe approved text."}
			m := drive(t, src, "x", append([]tea.Msg{sized(100, 20)}, tc.keys...)...)
			rows := strings.Split(screenOf(m), "\n")
			if !strings.Contains(screenOf(m), "The approved text.") || strings.TrimSpace(rows[0]) != tc.title {
				t.Errorf("s opened, under the title %q:\n%s", tc.title, screenOf(m))
			}
		})
	}

	// End goes to the end of a spec taller than the screen.
	b := &Build{Spec: "x", Started: now, Approved: approved}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}},
		text: "# Spec\n\n" + strings.Repeat("A line.\n\n", 20) + "The last line."}
	m := drive(t, src, "x", sized(100, 8), press(tea.KeyEnter), press('s'), press(tea.KeyEnd))
	if shown := screenOf(m); !strings.Contains(shown, "The last line.") || strings.Contains(shown, "# Spec") {
		t.Errorf("end did not go to the spec's last line:\n%s", shown)
	}
}

// TestOpensFile holds that a click on a line of a spec's text opens the file the line names. The line names the file
// by its absolute path, and the view underlines that path. A path that names no file is not underlined, and a click
// on it opens nothing. When open fails, the footer shows its error.
func TestOpensFile(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "after.png")
	if err := os.WriteFile(shot, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	var opened []string
	b := &Build{Spec: "x", Started: time.Now(), Approved: "0123456789abcdef"}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}, opened: &opened,
		text: "# Spec\n\nThe page now:\n\n- `" + shot + "`\n- `" + filepath.Join(dir, "gone.png") + "`\n"}
	click := func(m model, text string) model {
		x, y := locate(t, m, text)
		return sendAll(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	}

	m := drive(t, src, "x", sized(len(shot)+40, 20), press(tea.KeyEnter), press('s'))
	underlined := func(text string) bool {
		x, y := locate(t, m, text)
		emu := cvt.NewEmulator(m.w, m.h)
		_, _ = emu.WriteString(strings.ReplaceAll(m.View().Content, "\n", "\r\n"))
		return emu.CellAt(x, y).Style.Underline != 0
	}
	if !underlined("after.png") || underlined("gone.png") {
		t.Errorf("the view does not underline the path of the file that exists, and that path alone:\n%s", screenOf(m))
	}

	m = click(click(m, "gone.png"), "after.png")
	if !slices.Equal(opened, []string{shot}) {
		t.Errorf("clicks on a missing file's line, then on %s, opened %q; want that file alone", shot, opened)
	}

	src.openErr = errors.New("no app opens it")
	m = drive(t, src, "x", sized(len(shot)+40, 20), press(tea.KeyEnter), press('s'))
	if m = click(m, "after.png"); !strings.Contains(screenOf(m), "✗ no app opens it") {
		t.Errorf("the footer does not say why the file would not open:\n%s", screenOf(m))
	}
}

// colorOf answers the color the first cell of text is drawn in, as a terminal draws the view.
func colorOf(t *testing.T, m model, text string) color.Color {
	t.Helper()
	fg, _ := colorsOf(t, m, text)
	return fg
}

// colorsOf answers the color and background of text's first cell, as a terminal draws the view.
func colorsOf(t *testing.T, m model, text string) (fg, bg color.Color) {
	t.Helper()
	x, y := locate(t, m, text)
	emu := cvt.NewEmulator(m.w, m.h)
	_, _ = emu.WriteString(strings.ReplaceAll(m.View().Content, "\n", "\r\n"))
	style := emu.CellAt(x, y).Style
	return style.Fg, style.Bg
}

// dark is the theme of a terminal that has not said its background is light.
var dark = newTheme(true)

func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == b
	}

	r1, g1, b1, _ := a.RGBA()
	r2, g2, b2, _ := b.RGBA()
	return r1 == r2 && g1 == g2 && b1 == b2
}

// source is a Source that answers what a test gives it.
type source struct {
	specs, monitors []Spec
	// calls are each session's stretch of its stream.
	calls map[string]claude.Recounted
	text  string
	// opened holds each path Open was asked for, in order. openErr is what Open answers.
	opened  *[]string
	openErr error
}

func (s source) Open(_ context.Context, path string) error {
	if s.opened != nil {
		*s.opened = append(*s.opened, path)
	}

	return s.openErr
}

func (s source) Specs(context.Context) ([]Spec, error)        { return slices.Clone(s.specs), nil }
func (s source) Recount(r *Run) (claude.Recounted, error)     { return s.calls[r.Session], nil }
func (s source) Text(context.Context, *Build) (string, error) { return s.text, nil }
func (s source) Monitors(context.Context) ([]Spec, error)     { return slices.Clone(s.monitors), nil }

// drive starts a model on src, opened on the spec name, and sends it each message in turn. It carries out each
// command the model answers. Its first message is the terminal's size, from sized.
func drive(t *testing.T, src Source, name string, msgs ...tea.Msg) model {
	t.Helper()
	m := newModel(src, name, 0)
	return sendAll(send(m, m.Init()), msgs...)
}

// sized is the size of a terminal of w by h cells.
func sized(w, h int) tea.Msg { return tea.WindowSizeMsg{Width: w, Height: h} }

func send(m model, cmd tea.Cmd) model {
	if cmd == nil {
		return m
	}

	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = send(m, c)
		}
	case nil:
	default:
		next, more := m.Update(msg)
		m = send(next.(model), more)
	}

	return m
}

func screenOf(m model) string { return ansi.Strip(m.View().Content) }

func locate(t *testing.T, m model, text string) (x, y int) {
	t.Helper()
	found := 0
	for i, line := range strings.Split(screenOf(m), "\n") {
		if before, _, ok := strings.Cut(line, text); ok {
			x, y = ansi.StringWidth(before), i
			found += strings.Count(line, text)
		}
	}

	if found != 1 {
		t.Fatalf("%q is on screen %d times, not once:\n%s", text, found, screenOf(m))
	}

	return x, y
}

func press(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

// TestMarkdown holds how the view draws Markdown: as written. A line of prose wider than the view wraps under its own
// text. A table's row and a fenced line are cut at the view's edge instead. Then h and l scroll to the rest.
func TestMarkdown(t *testing.T) {
	long := strings.Repeat("word ", 12)
	for _, tc := range []struct {
		name, text string
		// keys are pressed on the spec text, and shows is what the screen's body then shows.
		keys  []tea.Msg
		shows string
		// colored is a text whose first cell has a color, and plain one whose first cell has none. Either may be "".
		colored, plain string
	}{
		{"prose wraps under its list item's text", "1. " + long, nil,
			"1. word word word word word word\n   word word word word word word", "", ""},
		{"a wrapped row keeps its line's color", "`" + long + "`", nil,
			"`word word word word word word word\nword word word word word `", "word word word word word `", ""},
		{"a table's row is cut", "| " + long + "|", nil, "| word word word word word word wo…", "", ""},
		{"a fenced line is cut", "```\n" + long + "\n```", nil, "```\nword word word word word word word…\n```", "", ""},
		{"l scrolls sideways", "| " + long + "|", []tea.Msg{press('l')}, " word word word word word word word", "", ""},
		{"a fence in a list item is colored by its language, with a blank line after it",
			"- An item:\n\n  ```go\n  func X() {}\n  ```\n\n  The text after.", nil,
			"- An item:\n\n  ```go\n  func X() {}\n  ```\n\n  The text after.", "func", ""},
		{"a table in a list item keeps the blank line after it", "- A table:\n\n  | X | 42 |\n\n  The text after.", nil,
			"- A table:\n\n  | X | 42 |\n\n  The text after.", "", ""},
		{"no line's syntax reaches the next", "It fails when w < 0.\n\nThe plain prose after it.", nil,
			"It fails when w < 0.\n\nThe plain prose after it.", "", "The plain prose"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &Build{Spec: "x", Steps: []Step{&Run{Role: "build", Session: "s"}}}
			src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}, text: tc.text}
			m := drive(t, src, "x", append([]tea.Msg{sized(35, 20), press('s')}, tc.keys...)...)
			body := strings.Split(screenOf(m), "\n")[2:]
			if got := strings.Join(body, "\n"); !strings.HasPrefix(got, tc.shows+"\n") {
				t.Errorf("the body shows\n%s\nwant\n%s", got, tc.shows)
			}

			if tc.colored != "" && colorOf(t, m, tc.colored) == nil {
				t.Errorf("%q is drawn in the terminal's own color", tc.colored)
			}

			if tc.plain == "" {
				return
			}

			if got := colorOf(t, m, tc.plain); got != nil {
				t.Errorf("%q is drawn in %v, not the terminal's own color", tc.plain, got)
			}
		})
	}
}

// TestInlineCode holds that the spec text draws inline code as written, on the terminal's own background.
func TestInlineCode(t *testing.T) {
	b := &Build{Spec: "x", Steps: []Step{&Run{Role: "build", Session: "s"}}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}, text: "It shows `kiln tui`."}
	m := drive(t, src, "x", sized(35, 20), press('s'))
	shows(t, m, "(?m)^It shows `kiln tui`\\. *$")
	if _, bg := colorsOf(t, m, "`kiln tui`"); bg != nil {
		t.Errorf("`kiln tui` is drawn on %v, not the terminal's own background", bg)
	}
}

// TestLiveRun holds how the screen of a run in progress takes what its session writes while the developer reads. At the
// top, the view stays there, where a new call comes in. Scrolled down, the call at the top stays there, even for a
// read that arrives late. An answer that arrives is drawn above the calls.
func TestLiveRun(t *testing.T) {
	now := time.Now()
	calls := func(n int) claude.Recounted {
		var actions []claude.Action
		for i := range n {
			actions = append(actions, claude.Action{At: now, Tool: "Bash", Input: fmt.Sprintf("call %d", i)})
		}

		return claude.Recounted{Written: now, Actions: actions}
	}

	r := &Run{Role: "build", Session: "s", Why: "first run", Start: now, To: -1}
	src := source{specs: []Spec{{Name: "x", State: Running, Builds: []*Build{{Spec: "x", Steps: []Step{r}}}}},
		calls: map[string]claude.Recounted{"s": calls(20)}}
	m := drive(t, src, "x", sized(80, 12), press(tea.KeyEnter), press(tea.KeyEnter))
	tops := func(want string) {
		t.Helper()
		if top := strings.Split(screenOf(m), "\n")[3]; !strings.Contains(top, want) {
			t.Errorf("the view's top row is %q, want %q in it", top, want)
		}
	}

	tops("call 19 ")
	src.calls["s"] = calls(21)
	m = send(m, func() tea.Msg { return tick{} })
	tops("call 20 ")
	m = sendAll(m, press('j'), press('j'), press('j'))
	tops("call 17 ")
	src.calls["s"] = calls(23)
	m = send(m, func() tea.Msg { return tick{} })
	tops("call 17 ")
	late := calls(21)
	m = send(m, func() tea.Msg {
		return loaded{at: now, specs: src.specs, opened: runRef{buildRef{specRef{spec: "x"}, 0}, 0}, open: &late}
	})

	tops("call 17 ")
	answered := calls(23)
	answered.Answer = "Built x."
	src.calls["s"] = answered
	m = send(m, func() tea.Msg { return tick{} })
	tops("call 17 ")
	m = sendAll(m, press('g'))
	tops("Built x.")
}

// TestResumedRun holds the screen of a run that resumed its session after a failed gate, and is still running. Home's
// now panel names its round, and opens it. Its title names the run, its round and its role. Below the title come its
// time, its idle time, its refused calls, and its unknown cost.
func TestResumedRun(t *testing.T) {
	now := time.Now()
	first := &Run{Role: "build", Session: "s", Why: "first run", Start: now.Add(-time.Hour), End: now.Add(-time.Hour)}
	round := &Run{Role: "build", Session: "s", Why: "round 1 of 3", Round: 1, Rounds: 3, Start: now.Add(-time.Minute),
		To: -1}
	calls := claude.Recounted{Written: now, Actions: []claude.Action{
		{At: now, Tool: "Write", Input: ".kiln/specs/x.md", Failed: true, Refused: true, Cause: "no"},
		{At: now, Tool: "Bash", Input: "touch waiting", Open: true}}}
	b := &Build{Spec: "x", Started: first.Start, Steps: []Step{first, &Gate{Start: now, End: now}, round}}
	src := source{specs: []Spec{{Name: "x", State: Running, Builds: []*Build{b}}},
		calls: map[string]claude.Recounted{"s": calls}}
	m := drive(t, src, "", sized(120, 30))
	shows(t, m, `▶ x · build role · round 1 of 3 · running`)
	shows(t, sendAll(m, press(tea.KeyTab), press(tea.KeyEnter)),
		`(?m)^x · build 1 · run 2: round 1 of 3 · build role · session `,
		`(?m)^▶ running \S+ · idle \d+:\d\d · .* · 1 refused · .*cost \?`)
}

// TestNewBuild holds that a new build leaves both of home's selections where they were. So does a spec that moves
// in the list. The new build is listed first, and each build's row shows its own cost. Esc from a build goes back to
// home, still on the spec.
func TestNewBuild(t *testing.T) {
	now := time.Now()
	build := func(at time.Duration, cost float64) *Build {
		return &Build{Spec: "x", Started: now.Add(at), Cost: &cost, Steps: []Step{&Run{Role: "build", Session: "s",
			Start: now, End: now}}}
	}

	x := Spec{Name: "x", State: UAT, Builds: []*Build{build(-2*time.Hour, 0.01), build(-time.Hour, 0.02)}}
	src := source{specs: []Spec{x, {Name: "w", State: Queued}}}
	m := drive(t, src, "x", sized(100, 20), press(tea.KeyTab), press('j'))
	x.Builds = append(x.Builds, build(0, 0.03))
	src.specs[0], src.specs[1] = src.specs[1], x
	m = send(m, func() tea.Msg { return tick{} })
	listed := regexp.MustCompile(
		`builds of x · approved 3 times .*\n.*\n.* #3 .*\$0\.03 .*\n.* #2 .*\$0\.02 .*\n.* #1 .*\$0\.01 `)
	if !listed.MatchString(screenOf(m)) {
		t.Errorf("x's builds are not listed newest first, each with its cost:\n%s", screenOf(m))
	}

	if m = sendAll(m, press(tea.KeyEnter)); !strings.Contains(screenOf(m), "x · build 1 · ") {
		t.Errorf("enter opened another build than build 1:\n%s", screenOf(m))
	}

	if m = sendAll(m, press(tea.KeyEscape)); len(m.stack) != 1 || !listed.MatchString(screenOf(m)) {
		t.Errorf("esc from build 1 did not go back to home on x:\n%s", screenOf(m))
	}
}

// TestSpecsPanel holds how home's specs panel narrows its builds. A spec selected lists only its own, and Enter on
// it opens its newest. The row for all specs lists every build. A click on a spec selects it, and opens nothing.
func TestSpecsPanel(t *testing.T) {
	now := time.Now()
	build := func(spec string, at time.Duration) *Build {
		return &Build{Spec: spec, Started: now.Add(at), Steps: []Step{&Run{Role: "build", Session: "s", Start: now}}}
	}

	src := source{specs: []Spec{{Name: "new", State: Queued},
		{Name: "x", State: UAT, Builds: []*Build{build("x", -3*time.Hour), build("x", -time.Hour)}},
		{Name: "y", State: UAT, Builds: []*Build{build("y", -2*time.Hour)}}}}
	m := drive(t, src, "", sized(100, 20))
	if !regexp.MustCompile(`recent builds .*\n.*\n.* x .*\n.* y .*\n.* x `).MatchString(screenOf(m)) {
		t.Errorf("home does not list every build, newest first:\n%s", screenOf(m))
	}

	x, y := locate(t, m, "◆ y")
	m = sendAll(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	switch shown := screenOf(m); {
	case len(m.stack) != 1, !strings.Contains(shown, "builds of y · approved once"), strings.Contains(shown, "#2"):
		t.Errorf("a click on y did not list y's one build on home:\n%s", shown)
	}

	if m = sendAll(m, press('k'), press(tea.KeyEnter)); !strings.Contains(screenOf(m), "x · build 2 · ") {
		t.Errorf("enter on x did not open its newest build:\n%s", screenOf(m))
	}

	m = sendAll(m, press(tea.KeyEscape), press('k'), press(tea.KeyEnter))
	switch {
	case len(m.stack) != 1, !strings.Contains(screenOf(m), "no build yet"):
		t.Errorf("enter on a spec with no build opened a screen:\n%s", screenOf(m))
	}
}

// TestKeyList holds that while the key list shows, only a key that closes it or quits does anything. The wheel does
// nothing. A click closes it, and opens nothing. On home, the ? key types a question mark while the filter takes text.
func TestKeyList(t *testing.T) {
	now := time.Now()
	b := &Build{Spec: "x", Started: now, Steps: []Step{&Run{Role: "build", Session: "s", Why: "first run", Start: now,
		End: now}}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}}
	m := drive(t, src, "", sized(100, 20), press('?'), press('j'), press(tea.KeyTab),
		tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelDown})
	switch {
	case !strings.Contains(screenOf(m), "? or esc closes this"), m.focus != specsPane, m.sel[specsPane] != 0:
		t.Errorf("a key reached the screen under the key list, or closed it:\n%s", screenOf(m))
	}

	x, y := locate(t, m, "◆ x")
	if m = sendAll(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}); m.keysShown || len(m.stack) != 1 {
		t.Errorf("a click left the key list open, or opened a screen:\n%s", screenOf(m))
	}

	if m = sendAll(m, press('/'), tea.KeyPressMsg{Code: '?', Text: "?"}); m.keysShown || m.filter != "?" {
		t.Errorf("? while the filter takes text is not text: the filter is %q", m.filter)
	}
}

// sendAll sends m each message in turn. It carries out each command the model answers.
func sendAll(m model, msgs ...tea.Msg) model {
	for _, msg := range msgs {
		m = send(m, func() tea.Msg { return msg })
	}

	return m
}

// TestNarrow holds that in a narrow or short terminal, each footer still names ?, and esc where it goes back. The
// key list fits.
func TestNarrow(t *testing.T) {
	now := time.Now()
	b := &Build{Spec: "x", Started: now, Steps: []Step{&Run{Role: "build", Session: "s", Why: "first run", Start: now,
		End: now}}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}}
	for _, keys := range [][]tea.Msg{nil, {press(tea.KeyEnter)}, {press(tea.KeyEnter), press(tea.KeyEnter)}} {
		rows := strings.Split(screenOf(drive(t, src, "x", append([]tea.Msg{sized(80, 24)}, keys...)...)), "\n")
		switch foot := rows[len(rows)-1]; {
		case !strings.Contains(foot, "? keys"), strings.Contains(foot, "esc back") != (len(keys) > 0),
			strings.Contains(foot, "…"):
			t.Errorf("the footer is %q", foot)
		}
	}

	m := drive(t, src, "x", sized(80, 12), press(tea.KeyEnter), press(tea.KeyEnter), press('?'))
	switch shown := screenOf(m); {
	case len(strings.Split(shown, "\n")) != 12, !strings.Contains(shown, "? or esc closes"),
		!strings.Contains(shown, "q ctrl+c"):
		t.Errorf("the key list does not fit 12 rows:\n%s", shown)
	}
}

// TestKeyListScrolls holds that a key list too wide for the terminal scrolls. Each j shows one key more, and k one
// key back. Its last line says more follow, until the last key shows. A list that fits starts at its first key.
func TestKeyListScrolls(t *testing.T) {
	now := time.Now()
	b := &Build{Spec: "x", Started: now, Steps: []Step{&Run{Role: "build", Session: "s", Why: "first run", Start: now,
		End: now}}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}}}
	keys := keyLines(runScreen)
	// shows finds a key's row in the box. It cuts each row at 100 columns, and reads runs of spaces as one.
	shows := func(m model, l keyLine) bool {
		for row := range strings.SplitSeq(screenOf(m), "\n") {
			cut := strings.Join(strings.Fields(ansi.Truncate(row, 100, "")), " ")
			if strings.Contains(cut, "│ "+l.keys+" "+l.desc+" │") {
				return true
			}
		}

		return false
	}

	for _, h := range []int{5, 7} {
		rows := h - 4
		m := drive(t, src, "x", sized(100, h), press(tea.KeyEnter), press(tea.KeyEnter), press('?'))
		for top := range len(keys) - rows + 1 {
			switch more := strings.Contains(screenOf(m), "↓ more"); {
			case len(strings.Split(screenOf(m), "\n")) != h, !shows(m, keys[top]), !shows(m, keys[top+rows-1]),
				top > 0 && shows(m, keys[top-1]), more != (top+rows < len(keys)):
				t.Fatalf("at %d rows, after %d j, the list does not start at %q:\n%s", h, top, keys[top].desc,
					screenOf(m))
			}

			m = sendAll(m, press('j'))
		}

		if m = sendAll(m, press('k')); !shows(m, keys[len(keys)-rows-1]) {
			t.Errorf("at %d rows, k does not show %q again:\n%s", h, keys[len(keys)-rows-1].desc, screenOf(m))
		}
	}

	m := drive(t, src, "x", sized(100, 30), press(tea.KeyEnter), press(tea.KeyEnter), press('?'), press('j'),
		press('j'), sized(100, 7))
	if !shows(m, keys[0]) {
		t.Errorf("j moved a list that fits, so it opens part way down after a resize:\n%s", screenOf(m))
	}
}

// TestRunAnswer holds that an audit's run shows its whole answer as Markdown. Its headings and inline code are
// colored, and its prose is not. An answer longer than the screen shows the rest once the developer pages down.
func TestRunAnswer(t *testing.T) {
	now := time.Now()
	const answer = "# Audit of x\n\nI read package `scratch` and the code of acceptance test 1.\n\n" +
		"## What I checked\n\n" +
		"- `X` answers 42, as test 1's Then says.\n- The test calls `scratch.X` through the package's API.\n" +
		"- No exported name lacks a doc comment.\n\n## What I did not check\n\n" +
		"- The gate's own commands, which kiln runs.\n- Any package the build did not change.\n\n## Findings\n\n" +
		"None. Each line of this answer is shown in the view.\n\nThe answer ends with its count.\n\n" +
		"read 1 directory, found 0, reported 0"
	b := &Build{Spec: "x", Started: now, Steps: []Step{
		&Run{Role: "build", Session: "s1", Why: "first run", Start: now, End: now},
		&Run{Role: "audit", Session: "s2", Why: "audit, try 1", Start: now, End: now}}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}},
		calls: map[string]claude.Recounted{"s2": {Answer: answer}}}
	m := drive(t, src, "x", sized(100, 20), press(tea.KeyEnter), press('j'), press(tea.KeyEnter))
	shows(t, m, `(?m)^x · build 1 · run 2: audit, try 1 · audit role · session `, `(?m)^# Audit of x *$`,
		"(?m)^I read package `scratch` and the code of acceptance test 1\\. *$", `(?m)^## What I checked *$`,
		"(?m)^- `X` answers 42, as test 1's Then says\\. *$",
		"(?m)^- The test calls `scratch\\.X` through the package's API\\. *$",
		`(?m)^- No exported name lacks a doc comment\. *$`, `(?m)^## What I did not check *$`,
		`(?m)^- The gate's own commands, which kiln runs\. *$`, `(?m)^- Any package the build did not change\. *$`)
	if strings.Contains(screenOf(m), "The answer ends with its count") {
		t.Errorf("the answer's end shows on its first page:\n%s", screenOf(m))
	}

	for _, colored := range []string{"# Audit of x", "## What I checked", "`scratch`"} {
		if colorOf(t, m, colored) == nil {
			t.Errorf("%q is drawn in the terminal's own color:\n%s", colored, screenOf(m))
		}
	}

	if got := colorOf(t, m, "I read package"); got != nil {
		t.Errorf("the answer's prose is drawn in %v, not the terminal's own color", got)
	}

	m = sendAll(m, press(tea.KeySpace))
	shows(t, m, `(?m)^## Findings *$`, `(?m)^None\. Each line of this answer is shown in the view\. *$`,
		`(?m)^The answer ends with its count\. *$`, `(?m)^read 1 directory, found 0, reported 0 *$`)
	if colorOf(t, m, "## Findings") == nil {
		t.Errorf("## Findings is drawn in the terminal's own color:\n%s", screenOf(m))
	}
}

// TestKeyLists holds that ? on each screen of a build lists every key that screen takes, over the screen. Esc closes
// the list, and the screen shows again. Home's footer names its keys.
func TestKeyLists(t *testing.T) {
	now := time.Now()
	call := claude.Action{At: now, Tool: "Bash", Input: `cp -R "$WORK/_given/right/." .`, Took: 50 * time.Millisecond}
	b := &Build{Spec: "x", Approved: "0123456789abcdef", Size: 1, Started: now, Outcome: "landed", Ended: Landed,
		Steps: []Step{&Run{Role: "build", Session: "s", Why: "first run", Start: now, End: now.Add(time.Second)},
			&Gate{Start: now, End: now.Add(time.Second), Passed: true},
			&Run{Role: "audit", Session: "a", Why: "audit, try 1", Start: now, End: now.Add(time.Second)},
			&Gate{Start: now, End: now.Add(2 * time.Second), Passed: true, Landing: true}}}
	src := source{specs: []Spec{{Name: "x", State: Landed, Builds: []*Build{b}}},
		calls: map[string]claude.Recounted{"s": {Answer: "Built x.", Actions: []claude.Action{call}}},
		text: "# Spec 1: x\n\n## Overview\n\nX answers.\n\n## Acceptance tests\n\n### 1. X answers\n\n" +
			"- **Given**: nothing.\n- **When**: X is called.\n"}
	scrolls := []string{"j ↓", "k ↑", "f space pgdn", "b pgup", "d ctrl+d", "u ctrl+u", "h ←", "l →", "g home",
		"G end"}
	m := drive(t, src, "", sized(120, 30))
	if foot := footOf(m); !regexp.MustCompile(`^ j/k select · tab panel · / filter · enter open · ` +
		`s spec as approved · \? keys · q quit *$`).MatchString(foot) {
		t.Errorf("home's footer is %q", foot)
	}

	// Each screen opens from the one before, by the keys open. row is a row of it that the key list covers.
	for _, tc := range []struct {
		name string
		open []tea.Msg
		row  string
		// keys are the rows of the key list, each a binding's keys. lacks is a row it must not hold.
		keys  []string
		lacks string
	}{
		{"home", nil, `(?m) x +✓ landed +1 test `,
			[]string{"j ↓", "k ↑", "tab", "shift+tab", "/", "enter", "s", "esc", "?", "q ctrl+c"}, ""},
		{"a build", []tea.Msg{press('j'), press(tea.KeyEnter)}, `(?m)^ +gate +✓ passed · landing +\d+[sm] *$`,
			[]string{"j ↓", "k ↑", "space pgdn", "b pgup", "g home", "G end", "enter", "s", "esc", "?", "q ctrl+c"},
			""},
		{"a run", []tea.Msg{press(tea.KeyEnter)}, `(?m)^  \d\d:\d\d:\d\d Bash +cp -R .* +\d+\.\ds *$`,
			append(slices.Clone(scrolls), "s", "esc", "?", "q ctrl+c"), ""},
		{"the spec text", []tea.Msg{press('s')}, `(?m)^- \*\*Given\*\*: nothing\. *$`,
			append(slices.Clone(scrolls), "esc", "?", "q ctrl+c"), "│ s  "},
	} {
		m = sendAll(m, tc.open...)
		shows(t, m, tc.row)
		m = sendAll(m, tea.KeyPressMsg{Code: '?', Text: "?"})
		listed := screenOf(m)
		if !regexp.MustCompile(`│ keys +│`).MatchString(listed) {
			t.Errorf("%s: the key list has no title keys:\n%s", tc.name, listed)
		}

		for _, k := range tc.keys {
			if !strings.Contains(listed, "│ "+k+"  ") {
				t.Errorf("%s: the key list names no %q:\n%s", tc.name, k, listed)
			}
		}

		switch {
		case tc.lacks != "" && strings.Contains(listed, tc.lacks),
			regexp.MustCompile(tc.row).MatchString(listed):
			t.Errorf("%s: the key list holds %q, or does not cover %s:\n%s", tc.name, tc.lacks, tc.row, listed)
		}

		if m = sendAll(m, press(tea.KeyEscape)); strings.Contains(screenOf(m), "│ keys ") {
			t.Errorf("%s: esc left the key list open:\n%s", tc.name, screenOf(m))
		}

		shows(t, m, tc.row)
	}

	shows(t, m, `(?m)^x · as approved at 0123456789ab *$`)
}

// TestGauges holds home's gauges panel: a row per gauge, with its newest line. Its readings follow, as kiln wrote
// them, each beside its spec. A crossed reading is red beside ✗. One read against another line shows it, and an
// unknown one shows as ?.
func TestGauges(t *testing.T) {
	now := time.Now()
	value := func(v float64) *float64 { return &v }
	landed := func(spec string, at time.Time, readings ...Reading) *Build {
		return &Build{Spec: spec, Started: at, Outcome: "landed", Ended: Landed, Readings: readings, Steps: []Step{
			&Run{Role: "build", Why: "first run", Start: at, End: at.Add(time.Minute)},
		}}
	}

	// billing's build started first, but checkout-flow's landing was read first, as an amended spec accepted late
	// lands.
	a := landed("checkout-flow", now.Add(-time.Hour),
		Reading{Gauge: "files changed", At: now.Add(-3 * time.Minute), Value: value(2), Line: "≤ 9"},
		Reading{Gauge: "mutation score", At: now.Add(-3 * time.Minute), Value: value(70.5), Line: "≥ 80",
			Crossed: true})
	b := landed("billing", now.Add(-2*time.Hour),
		Reading{Gauge: "files changed", At: now.Add(-2 * time.Minute), Value: value(4), Line: "≤ 3", Crossed: true},
		Reading{Gauge: "mutation score", At: now.Add(-2 * time.Minute), Line: "≥ 80"})
	src := source{specs: []Spec{{Name: "checkout-flow", State: UAT, Builds: []*Build{a}}, {Name: "billing",
		State: UAT, Builds: []*Build{b}}}}
	m := drive(t, src, "", sized(120, 30))
	// The trend above it keeps its tiles.
	for _, want := range []string{`╭ gauges ─+╮\n`,
		`│✗ files changed ≤ 3 · 1 of 2 above  checkout-flow 2 \(≤ 9\) · billing 4 +│\n`,
		`│\? mutation score ≥ 80 · 1 of 2 below  checkout-flow 70\.5 · billing \? +│\n`, `││newest `} {
		if !regexp.MustCompile(want).MatchString(screenOf(m)) {
			t.Errorf("no row matches %s on the screen\n%s", want, screenOf(m))
		}
	}

	// In a narrow pane, the panels stay apart, and a row too narrow for every reading keeps the newest.
	narrow := drive(t, src, "", sized(48, 20))
	for _, want := range []string{`│◆ checkout-fl… UAT││cost `, `│\? mutation score ≥ 80  bi…│\n`} {
		if !regexp.MustCompile(want).MatchString(screenOf(narrow)) {
			t.Errorf("no row matches %s on the screen\n%s", want, screenOf(narrow))
		}
	}

	if got := colorOf(t, m, "70.5"); !sameColor(got, dark.failed.GetForeground()) {
		t.Errorf("the crossed reading is drawn in %v, want red", got)
	}

	// A gauge whose readings each hold its line shows ✓, and counts no crossing.
	held := source{specs: []Spec{
		{Name: "a", State: UAT, Builds: []*Build{landed("a", now.Add(-time.Hour),
			Reading{Gauge: "count", At: now.Add(-2 * time.Minute), Value: value(1), Line: "≤ 5"})}},
		{Name: "b", State: UAT, Builds: []*Build{landed("b", now.Add(-time.Hour),
			Reading{Gauge: "count", At: now.Add(-time.Minute), Value: value(2), Line: "≤ 5"})}}}}
	shows(t, drive(t, held, "", sized(120, 30)), `│✓ count ≤ 5  a 1 · b 2 +│\n`)
}

// TestRepositoryGauge holds the gauges panel's row of a gauge that monitors name, below its row of landings. It holds
// their readings of the whole repository, oldest first. Two monitors share it. A monitor's readings alone show the
// panel, and a panel too short for both rows marks the cut.
func TestRepositoryGauge(t *testing.T) {
	now := time.Now()
	value := func(v float64) *float64 { return &v }
	read := func(ago time.Duration, v *float64, crossed bool) Reading {
		return Reading{Gauge: "health", At: now.Add(-ago), Value: v, Line: "≥ 10", Crossed: crossed}
	}

	monitors := []Spec{
		{Name: "code-health", State: Healthy, Monitor: &Monitor{Result: "healthy",
			Readings: []Reading{read(3*time.Hour, value(8), true), read(time.Hour, value(9), true)}}},
		{Name: "lint", State: Healthy, Monitor: &Monitor{Result: "couldn't run",
			Readings: []Reading{read(2*time.Hour, nil, false)}}},
	}

	alone := drive(t, source{monitors: monitors}, "", sized(120, 30))
	want := `│✗ health, repository ≥ 10 · 2 of 3 below  8 · \? · 9 +│\n`
	if !regexp.MustCompile(want).MatchString(screenOf(alone)) {
		t.Errorf("no row matches %s on the screen\n%s", want, screenOf(alone))
	}

	landed := &Build{Spec: "languages", Started: now, Outcome: "landed", Ended: Landed,
		Readings: []Reading{read(30*time.Minute, value(9), true)}}
	src := source{specs: []Spec{{Name: "languages", State: UAT, Builds: []*Build{landed}}}, monitors: monitors}
	both := drive(t, src, "", sized(120, 30))
	want = `│✗ health ≥ 10 · 1 of 1 below  languages 9 +│\n[│ ]+` +
		`│✗ health, repository ≥ 10 · 2 of 3 below  8 · \? · 9 +│\n`
	if !regexp.MustCompile(want).MatchString(screenOf(both)) {
		t.Errorf("no rows match %s on the screen\n%s", want, screenOf(both))
	}

	// A panel too short for both rows says it cut one.
	short := drive(t, src, "", sized(120, 20))
	if want := `╭ gauges \+1 ─+╮\n`; !regexp.MustCompile(want).MatchString(screenOf(short)) {
		t.Errorf("no row matches %s on the screen\n%s", want, screenOf(short))
	}
}

// TestFixOutcomes holds that a failed fix is red beside ✗. A fix that met a usage limit, or lost its connection, is in
// a session's color, beside ▶. The specs panel marks its monitor the same.
func TestFixOutcomes(t *testing.T) {
	for outcome, ended := range map[string]State{
		"session failed": Failed, "couldn't run": CouldNotRun, "usage limit": Limited, "no connection": Offline,
	} {
		want, glyph := dark.failed.GetForeground(), "✗"
		if ended == Limited || ended == Offline {
			want, glyph = dark.agent.GetForeground(), "▶"
		}

		fix := &Build{Spec: "deps", Started: time.Now().Add(-time.Hour), Outcome: outcome, Fix: true, Ended: ended}
		src := source{specs: []Spec{{Name: "x", State: UAT}}, monitors: []Spec{{Name: "deps", State: ended,
			Builds: []*Build{fix}, Monitor: &Monitor{Result: outcome}}}}
		// The selected row is reversed, so the specs panel's color is read with x selected.
		specs, builds := drive(t, src, "", sized(140, 30)), drive(t, src, "deps", sized(140, 30))
		shows(t, specs, `│`+glyph+` deps +`+ended.String()+` *│`)
		shows(t, builds, `#1 +`+glyph+` `+outcome)
		for text, m := range map[string]model{glyph + " deps": specs, glyph + " " + outcome: builds} {
			if got := colorOf(t, m, text); !sameColor(got, want) {
				t.Errorf("%q is drawn in %v, want %v", text, got, want)
			}
		}
	}
}

// TestGaugeRowCost holds that readings too old to fit add no allocations to a gauge's row, and never show. 40 times
// the readings allocate under twice the bytes, and show the same newest ones. A count of bytes, unlike a time, ignores
// the load.
func TestGaugeRowCost(t *testing.T) {
	start := time.Now()
	draw := func(n int) (string, uint64) {
		rs := make([]Reading, n)
		for i := range rs {
			v := float64(i % 10)
			rs[i] = Reading{Gauge: "health", At: start.Add(time.Duration(i) * time.Hour), Value: &v, Line: "≥ 10"}
		}

		specs := []Spec{{Name: "code-health", Monitor: &Monitor{Readings: rs}}}
		cost := uint64(1<<64 - 1)
		var text string
		for range 3 {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			text = model{specs: specs, theme: dark}.gaugeRows(150)[0].text
			runtime.ReadMemStats(&after)
			cost = min(cost, after.TotalAlloc-before.TotalAlloc)
		}

		return text, cost
	}

	few, fewCost := draw(500)
	many, manyCost := draw(20_000)
	if many != few {
		t.Errorf("20,000 readings show\n%s\nwant the newest, as 500 show\n%s", many, few)
	}

	if manyCost >= 2*fewCost {
		t.Errorf("20,000 readings allocated %d bytes, 500 allocated %d: want under twice as many", manyCost, fewCost)
	}
}

// TestNarrowGauge holds that the narrowest home still draws a row of a monitor's gauge.
func TestNarrowGauge(t *testing.T) {
	v := 9.0
	rs := make([]Reading, 5)
	for i := range rs {
		rs[i] = Reading{Gauge: "health", At: time.Now().Add(time.Duration(i) * time.Hour), Value: &v, Line: "≥ 10"}
	}

	src := source{specs: []Spec{{Name: "x", State: UAT}},
		monitors: []Spec{{Name: "code-health", Monitor: &Monitor{Readings: rs}}}}
	for _, w := range []int{homeW, homeW + 1} {
		if m := drive(t, src, "", sized(w, 30)); !strings.Contains(screenOf(m), "✓ health, reposit") {
			t.Errorf("at %d columns, no gauge row is on the screen\n%s", w, screenOf(m))
		}
	}
}

// TestNowLanes holds that the now pane shows the run at work in each lane, the spec's above the fix's. A fix's
// session that sits idle shows there too, marked as idle. Enter opens the run selected there.
func TestNowLanes(t *testing.T) {
	now := time.Now()
	build := &Run{Role: "build", Session: "b", Why: "first run", Start: now, To: -1}
	fix := &Run{Role: "deps", Session: "f", Why: "first run", Start: now.Add(-10 * time.Minute), To: -1}
	src := source{
		specs: []Spec{{Name: "x", State: Running, Builds: []*Build{{Spec: "x", Steps: []Step{build}}}}},
		monitors: []Spec{{Name: "deps", State: Running, Monitor: &Monitor{Result: "fix building"},
			Builds: []*Build{{Spec: "deps", Fix: true, Steps: []Step{fix}}}}},
		calls: map[string]claude.Recounted{"b": {Written: now}, "f": {Written: now.Add(-5 * time.Minute)}},
	}

	m := drive(t, src, "", sized(140, 30))
	_, specAt := locate(t, m, "▶ x · build role")
	_, fixAt := locate(t, m, "▶ deps · deps role")
	_, idleAt := locate(t, m, "▶ idle 5:00, in no call")
	if specAt >= fixAt || idleAt != fixAt+1 {
		t.Errorf("the spec's run is on row %d, the fix's on %d, and its idle line on %d; want the spec's above, "+
			"and the fix's idle line below its own:\n%s", specAt, fixAt, idleAt, screenOf(m))
	}

	m = sendAll(m, press(tea.KeyTab), press(tea.KeyTab), press('j'), press(tea.KeyEnter))
	if s := m.top(); s.kind != runScreen || s.spec != "deps" {
		t.Errorf("enter on the fix's run opened screen %v of %q, want the fix's run:\n%s", s.kind, s.spec,
			screenOf(m))
	}
}

// TestFooterKeys holds that no footer names a key a MacBook lacks, such as End or Page Down.
func TestFooterKeys(t *testing.T) {
	lacks := regexp.MustCompile(`(?i)end|home|pg|page|[↑↓←→]`)
	for k, keys := range keyMaps {
		for _, b := range keys.foot {
			if lacks.MatchString(b.Help().Key) {
				t.Errorf("the footer of screen %d names %q, a key a MacBook lacks", k, b.Help().Key)
			}
		}
	}
}

// TestPagingKeys holds that each footer names the keys that open the next screen, and space/b and g/G. Space and b
// page down and up, and g and G go to the top and the end.
func TestPagingKeys(t *testing.T) {
	now := time.Now()
	run := func(role, session, why string) *Run {
		return &Run{Role: role, Session: session, Why: why, Start: now, End: now}
	}

	b := &Build{Spec: "x", Started: now, Steps: []Step{run("build", "s1", "first run"), run("audit", "s2", "audit"),
		run("build", "s3", "findings"), run("audit", "s4", "audit again"), run("build", "s5", "findings again"),
		run("audit", "s6", "audit last")}}
	src := source{specs: []Spec{{Name: "x", State: UAT, Builds: []*Build{b}}},
		calls: map[string]claude.Recounted{"s1": {Answer: "Built x.\nIt answers 42.\nIts test passes.\nIt reads the spec.\nIt is short.\nIt is done.",
			Actions: []claude.Action{{At: now, Tool: "Bash", Input: "go test ./..."}}}},
		text: "# Spec 1: x\n\n## Overview\n\nOne.\n\nTwo.\n\nThree.\n\nFour.\n\nFive.\n\nRevision 4."}
	// Each screen shows its pages in a terminal 7 rows tall.
	if foot := footOf(drive(t, src, "x", sized(120, 7))); !strings.Contains(foot, " enter ") {
		t.Errorf("home's footer %q names no enter", foot)
	}

	for name, tc := range map[string]struct {
		open []tea.Msg
		// names is the key the footer names that opens the next screen, beside space/b and g/G.
		names string
		pages
	}{
		"a build's runs": {[]tea.Msg{press(tea.KeyEnter)}, " enter ", pages{"1  build", "3  build", "6  audit"}},
		"a run": {[]tea.Msg{press(tea.KeyEnter), press(tea.KeyEnter)}, " s ",
			pages{"Built x.", "It reads the spec.", "Bash"}},
		"the spec text": {[]tea.Msg{press(tea.KeyEnter), press('s')}, " space/b ",
			pages{"# Spec 1: x", "One.", "Revision 4."}},
	} {
		t.Run(name, func(t *testing.T) {
			m := drive(t, src, "x", append([]tea.Msg{sized(120, 7)}, tc.open...)...)
			for _, named := range []string{" space/b ", " g/G ", tc.names} {
				if foot := footOf(m); !strings.Contains(foot, named) {
					t.Errorf("the footer %q names no%q", foot, named)
				}
			}

			wantPages(t, m, tc.pages)
		})
	}
}

// footOf is the last row of m's screen, its footer.
func footOf(m model) string {
	rows := strings.Split(screenOf(m), "\n")
	return rows[len(rows)-1]
}

// pages are texts that mark the pages of a screen that scrolls, of 3 pages or more. first shows on its first page
// alone, next on its second alone, and last on its last alone.
type pages struct{ first, next, last string }

// wantPages presses space, b, G and g on m in turn. After each, m shows the page that key goes to, as p marks it.
func wantPages(t *testing.T, m model, p pages) {
	t.Helper()
	first, next, last := p.first, p.next, p.last
	// G hides next too, so a G that only pages down fails.
	for _, step := range []struct {
		key    rune
		shown  string
		hidden []string
	}{{tea.KeySpace, next, []string{first, last}}, {'b', first, []string{next}}, {'G', last, []string{first, next}},
		{'g', first, []string{last}}} {
		m = sendAll(m, press(step.key))
		shown := screenOf(m)
		if !strings.Contains(shown, step.shown) || slices.ContainsFunc(step.hidden, func(h string) bool {
			return strings.Contains(shown, h)
		}) {
			t.Fatalf("after %q, want %q on screen, and none of %q:\n%s", step.key, step.shown, step.hidden, shown)
		}
	}
}
