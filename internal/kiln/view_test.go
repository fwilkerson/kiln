package kiln

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/gittest"
	"github.com/fwilkerson/kiln/internal/tui"
	"github.com/fwilkerson/practices/claim"
)

// TestView holds what the view reads from the book and the ledger. A spec the book no longer holds was accepted, or
// rejected when its last build was dropped. A
// build, and a run with no end line, runs only while the kiln fire that started it lives. An interrupt ends the run
// but leaves the build building. Specs come newest build first, after any
// with no build yet. Each run says why it started in the words of the spec's Terms. A build's gauge lines are its
// readings, each judged against the line it holds. A build's sums come from the ledger too.
func TestView(t *testing.T) {
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}

	r := &Repo{store: store{dir: t.TempDir()}}
	err := r.store.update(func(b *book) error {
		b.Specs = []*record{{Name: "live", State: building, Build: "b-live", PID: os.Getpid()},
			{Name: "gone", State: building, Build: "b-gone", PID: dead.Process.Pid},
			{Name: "lost", State: building, Build: "b-lost", PID: dead.Process.Pid},
			{Name: "next", State: queued, Build: "b-next"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	at := time.Now().Add(-time.Hour)
	line := func(build string, e entry) {
		at = at.Add(time.Minute)
		e.Build, e.At = build, at
		if err := r.store.write(e); err != nil {
			t.Fatal(err)
		}
	}

	run := func(build string, why reason, pid int, ended bool) {
		line(build, entry{Kind: startKind, Role: "build", Session: "s-" + build, PID: pid, reason: why})
		if ended {
			line(build, entry{Kind: endKind, Session: "s-" + build, Ended: endedResult})
		}
	}

	line("b-done", entry{Kind: builtKind, Spec: "done", Size: 2})
	for _, why := range []reason{{Why: whyFirst}, {Why: whyGate, Round: 1, Rounds: 3}, {Why: whyAudit, Try: 2},
		{Why: whyFindings}, {Why: whyConflict, Round: 2, Rounds: 3}, {Why: whyLanding, Round: 3, Rounds: 3},
		{Why: whyLimit}, {Why: whyInterrupted}, {}} {
		run("b-done", why, os.Getpid(), true)
	}

	line("b-done", entry{Kind: outcomeKind, Outcome: outAccepted})
	seven, five := 7.0, 5.0
	line("b-done", entry{Kind: gaugeKind, Gauge: "files", Value: &seven, AtMost: &five})
	line("b-done", entry{Kind: gaugeKind, Gauge: "score", AtLeast: &five})
	line("b-turned", entry{Kind: builtKind, Spec: "turned"})
	line("b-turned", entry{Kind: outcomeKind, Outcome: outWaits})
	line("b-turned", entry{Kind: outcomeKind, Outcome: outDropped})
	line("b-gone", entry{Kind: builtKind, Spec: "gone"})
	line("b-lost", entry{Kind: builtKind, Spec: "lost"})
	run("b-lost", reason{Why: whyFirst}, dead.Process.Pid, false)
	run("b-gone", reason{Why: whyFirst}, dead.Process.Pid, true)
	line("b-live", entry{Kind: builtKind, Spec: "live"})
	run("b-live", reason{Why: whyFirst}, os.Getpid(), true)
	line("b-live", entry{Kind: gateKind, End: at, Passed: false})
	run("b-live", reason{Why: whyGate, Round: 1, Rounds: 3}, os.Getpid(), false)

	specs, err := view{r}.Specs(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	got := shownSpecs(specs)
	want := []string{
		"next queued: ",
		"live running: 0 tests, first run ended, gate failed, round 1 of 3 running",
		"lost halted: 0 tests, first run lost",
		"gone halted: 0 tests, first run ended",
		"turned rejected: 0 tests",
		"done accepted: 2 tests, first run ended, round 1 of 3 ended, audit, try 2 ended, audit's findings ended, " +
			"conflict with main, round 2 of 3 ended, landing gate failed, round 3 of 3 ended, after a usage limit " +
			"ended, after kiln stopped ended, ? ended",
	}
	if g, w := strings.Join(got, "\n"), strings.Join(want, "\n"); g != w {
		t.Errorf("the view reads\n%s\nwant\n%s", g, w)
	}

	// One of the done build's runs gives no reason, so its rounds are unknown. Each of its runs ended. The live
	// build's round still runs, so its time and failed calls are unknown.
	done, live := specs[len(specs)-1].Builds[0], specs[1].Builds[0]
	if !claim.Holds(done.Rounds == nil, done.Took != nil, live.Took == nil, live.Failed == nil) {
		t.Errorf("done's rounds %v and time %v, want unknown and known; live's time %v and failed calls %v, want "+
			"unknown", done.Rounds, done.Took, live.Took, live.Failed)
	}

	readings := shownReadings(specs[len(specs)-1].Builds[0].Readings)
	wantRead := "files 7 ≤ 5 crossed true, at true\nscore ? ≥ 5 crossed false, at true"
	if g, w := strings.Join(readings, "\n"), wantRead; g != w {
		t.Errorf("the done build's readings are\n%s\nwant\n%s", g, w)
	}
}

// TestBuildsApart holds that a spec approved twice reads as two builds, oldest first. Each holds only its own runs
// and gates, its own outcome, and the cost of its own runs. Each run holds the totals and changed paths of its own
// end line.
func TestBuildsApart(t *testing.T) {
	r := &Repo{store: store{dir: t.TempDir()}}
	at := time.Now().Add(-time.Hour)
	line := func(build string, e entry) {
		at = at.Add(time.Minute)
		e.Build, e.At = build, at
		if err := r.store.write(e); err != nil {
			t.Fatal(err)
		}
	}

	run := func(build, role string, why reason, cost float64, changed ...string) {
		session := build + "-" + role
		line(build, entry{Kind: startKind, Role: role, Session: session, PID: os.Getpid(), reason: why})
		line(build, entry{Kind: endKind, Session: session, Ended: endedResult, Totals: &claude.Totals{CostUSD: &cost},
			Changed: changed})
	}

	line("b-1", entry{Kind: builtKind, Spec: "b"})
	run("b-1", "build", reason{Why: whyFirst}, 0.10)
	line("b-1", entry{Kind: gateKind, End: at})
	line("b-1", entry{Kind: outcomeKind, Outcome: outStopped})
	line("b-2", entry{Kind: builtKind, Spec: "b"})
	run("b-2", "build", reason{Why: whyFirst}, 0.20)
	line("b-2", entry{Kind: gateKind, End: at, Passed: true})
	run("b-2", "audit", reason{Why: whyAudit, Try: 1}, 0.01, "shot.png")
	line("b-2", entry{Kind: outcomeKind, Outcome: outLanded})

	specs, err := view{r}.Specs(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, s := range specs {
		for _, b := range s.Builds {
			steps := make([]string, len(b.Steps))
			for i, step := range b.Steps {
				steps[i] = shownCosted(step)
			}

			cost := "?"
			if b.Cost != nil {
				cost = fmt.Sprintf("$%.2f", *b.Cost)
			}

			got = append(got, fmt.Sprintf("%s %s %s: %s", s.Name, b.Ended, cost, strings.Join(steps, ", ")))
		}
	}

	want := []string{
		"b stopped $0.10: first run ended $0.10, gate failed",
		"b landed $0.21: first run ended $0.20, gate passed, audit, try 1 ended $0.01 changed [shot.png]",
	}
	if g, w := strings.Join(got, "\n"), strings.Join(want, "\n"); g != w {
		t.Errorf("the view reads\n%s\nwant\n%s", g, w)
	}
}

// shownSpecs words each spec as a line: its name, its state, and each build's size and steps.
func shownSpecs(specs []tui.Spec) []string {
	var shown []string
	for _, s := range specs {
		var steps []string
		for _, b := range s.Builds {
			steps = append(steps, fmt.Sprintf("%d tests", b.Size))
			for _, step := range b.Steps {
				steps = append(steps, shownStep(step))
			}
		}

		shown = append(shown, fmt.Sprintf("%s %s: %s", s.Name, s.State, strings.Join(steps, ", ")))
	}

	return shown
}

// shownReadings words each reading as a line of its gauge, value, line, crossing, and whether it has a time.
func shownReadings(readings []tui.Reading) []string {
	var shown []string
	for _, rd := range readings {
		value := "?"
		if rd.Value != nil {
			value = fmt.Sprint(*rd.Value)
		}

		shown = append(shown, fmt.Sprintf("%s %s %s crossed %v, at %v", rd.Gauge, value, rd.Line, rd.Crossed,
			!rd.At.IsZero()))
	}

	return shown
}

// shownCosted words a step as shownStep does, then a run's own cost, when known, and the paths it changed.
func shownCosted(step tui.Step) string {
	shown := shownStep(step)
	if r, ok := step.(*tui.Run); ok && r.Totals.CostUSD != nil {
		shown += fmt.Sprintf(" $%.2f", *r.Totals.CostUSD)
	}

	if r, ok := step.(*tui.Run); ok && len(r.Changed) > 0 {
		shown += fmt.Sprintf(" changed %v", r.Changed)
	}

	return shown
}

func shownStep(step tui.Step) string {
	switch s := step.(type) {
	case *tui.Gate:
		return map[bool]string{true: "gate passed", false: "gate failed"}[s.Passed]
	case *tui.Run:
		why := cmp.Or(s.Why, "?")
		switch {
		case s.Lost:
			return why + " lost"
		case s.End.IsZero() && s.To == -1:
			return why + " running"
		}

		return why + " ended"
	}

	return "?"
}

// TestResumedRunReadsItsOwn holds that a run which resumes its session starts where the session's stream ended.
// The view reads that run's calls and its whole answer alone, and none of the earlier run's.
func TestResumedRunReadsItsOwn(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), "claude")
	calling := `#!/bin/sh
cat >/dev/null
n=$(($(cat "$0.n" 2>/dev/null || echo 0) + 1))
echo $n >"$0.n"
echo '{"type":"assistant","message":{"id":"m'$n'","content":[{"type":"tool_use","id":"t'$n'","name":"Bash",'\
'"input":{"command":"call of run '$n'"}}],"usage":{}}}'
printf '%s\n' '{"type":"result","result":"Run '$n' is done.\nIts answer ends here."}'
`
	if err := os.WriteFile(program, []byte(calling), 0o700); err != nil {
		t.Fatal(err)
	}

	r := &Repo{store: store{dir: t.TempDir()},
		claude: claude.New(claude.Config{Program: program, Sessions: filepath.Join(t.TempDir(), "sessions")})}
	b := &build{r: r, rec: record{Name: "x", Build: "b1"}, out: io.Discard}
	b.set(nil, entry{Kind: builtKind, Spec: "x"})
	l := claude.Launch{Session: "0b0f5f6e-6d2a-4c38-9d3e-1f2a3b4c5d6e", Role: buildRole, Prompt: "Build x.",
		Dir: t.TempDir(), Silence: time.Minute}
	for _, why := range []reason{{Why: whyFirst}, {Why: whyGate, Round: 1, Rounds: 3}} {
		if _, err := b.runOnce(t.Context(), l, why, nil); err != nil {
			t.Fatal(err)
		}
	}

	specs, err := view{r}.Specs(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var calls []string
	for _, step := range specs[0].Builds[0].Steps {
		run, ok := step.(*tui.Run)
		if !ok {
			continue
		}

		counted, err := view{r}.Recount(run)
		if err != nil {
			t.Fatal(err)
		}

		var inputs []string
		for _, a := range counted.Actions {
			inputs = append(inputs, a.Input)
		}

		calls = append(calls, fmt.Sprintf("%s: %s → %s", run.Why, strings.Join(inputs, ", "), counted.Answer))
	}

	want := "first run: call of run 1 → Run 1 is done.\nIts answer ends here.\n" +
		"round 1 of 3: call of run 2 → Run 2 is done.\nIts answer ends here."
	if got := strings.Join(calls, "\n"); got != want {
		t.Errorf("the view reads each run's calls and answer as\n%s\nwant\n%s", got, want)
	}
}

// TestBeforeSpec3 holds how the view reads lines kiln wrote before spec 3, whose end lines hold no stream length. A
// run's bytes then end where its session's next run starts, or at the stream's end.
func TestBeforeSpec3(t *testing.T) {
	r := &Repo{store: store{dir: t.TempDir()}}
	at := time.Now().Add(-time.Hour)
	for _, e := range []entry{
		{Kind: builtKind, Spec: "old"},
		{Kind: startKind, Role: "build", Session: "build"},
		{Kind: endKind, Session: "build", Ended: endedResult},
		{Kind: startKind, Role: "audit", Session: "audit"},
		{Kind: endKind, Session: "audit", Ended: endedResult},
		{Kind: startKind, Role: "build", Session: "build", Streamed: 3000},
		{Kind: endKind, Session: "build", Ended: endedResult},
		{Kind: outcomeKind, Outcome: outLanded},
	} {
		at = at.Add(time.Minute)
		e.Build, e.At = "b-old", at
		if err := r.store.write(e); err != nil {
			t.Fatal(err)
		}
	}

	specs, err := view{r}.Specs(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, step := range specs[0].Builds[0].Steps {
		if run, ok := step.(*tui.Run); ok {
			got = append(got, fmt.Sprintf("%s %d to %d", run.Role, run.From, run.To))
		}
	}

	if g, w := strings.Join(got, ", "), "build 0 to 3000, audit 0 to -1, build 3000 to -1"; g != w {
		t.Errorf("the runs' bytes are %s, want %s", g, w)
	}
}

// TestStateOf holds where the view says a spec stands. A pause that a kiln fire took ends with that run, so the next
// kiln fire's build runs. An accepted spec that waits for the kiln fire building now is queued, not halted.
func TestStateOf(t *testing.T) {
	for name, tc := range map[string]struct {
		given record
		// next is true when a kiln fire, this test's process, takes the spec from the queue.
		next bool
		want tui.State
	}{
		"a build paused by its own kiln fire is paused": {given: record{State: building, Code: seat{Session: "s"},
			runner: runner{PID: os.Getpid(), Paused: time.Now().Add(time.Hour)}}, want: tui.Paused},
		"a pause ends with the kiln fire that took it": {given: record{State: queued, Code: seat{Session: "s"},
			runner: runner{Paused: time.Now().Add(-time.Hour)}}, next: true, want: tui.Running},
		"an accepted spec waits for the kiln fire building now": {given: record{State: queued, Code: seat{Session: "s"},
			Accepted: true}, want: tui.Queued},
	} {
		t.Run(name, func(t *testing.T) {
			rec := tc.given
			rec.Name = "x"
			b := book{Specs: []*record{&rec}}
			if tc.next {
				b.next(specsLane, "", os.Getpid())
			}

			if got := stateOf(&rec); got != tc.want {
				t.Errorf("the view says %s, want %s", got, tc.want)
			}
		})
	}
}

// TestMonitorReadings holds that the view reads a monitor's readings of its gauge from its monitor lines, oldest
// first. A line from before the monitor named the gauge is no reading, nor is one of another monitor.
func TestMonitorReadings(t *testing.T) {
	t.Parallel()
	h := gittest.New(t)
	r, repo := historyRepo(t, h)
	config := `{"gate": ["true"], "rounds": 1, "acceptanceTests": "acceptance/{spec}/"}`
	writeAll(t, repo, map[string]string{configFile: config + "\n"})
	writeMonitor(t, repo, "m", map[string]string{"gauge": "echo 0", "monitor.json": `{"atMost": 0}`, "command": "true"})
	writeMonitor(t, repo, "other", map[string]string{"command": "true"})
	h.CommitDir("main", repo)
	at, zero, two := time.Now().Add(-time.Hour), 0.0, 2.0
	for i, e := range []entry{
		{Monitor: "m", Found: foundHealthy},
		{Monitor: "m", Found: foundFix, Gauge: "m", Value: &two},
		{Monitor: "other", Found: foundHealthy, Gauge: "m", Value: &zero},
		{Monitor: "m", Found: foundCouldNot, Gauge: "m"},
		{Monitor: "m", Found: foundHealthy, Gauge: "m", Value: &zero},
	} {
		e.Kind, e.At, e.AtMost = monitorKind, at.Add(time.Duration(i)*time.Minute), &zero
		if err := r.store.write(e); err != nil {
			t.Fatal(err)
		}
	}

	monitors, err := view{r}.Monitors(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var read []string
	for _, rd := range monitors[0].Monitor.Readings {
		read = append(read, fmt.Sprintf("%s %s %s crossed %v", rd.Gauge, valueOf(rd.Value), rd.Line, rd.Crossed))
	}

	want := "m 2 ≤ 0 crossed true\nm ? ≤ 0 crossed false\nm 0 ≤ 0 crossed false"
	if got := strings.Join(read, "\n"); got != want || len(monitors[1].Monitor.Readings) > 0 {
		t.Errorf("m's readings are\n%s\nwant\n%s\nand other's are %v, want none", got, want,
			monitors[1].Monitor.Readings)
	}
}

// TestCutShortFix holds that a fix whose kiln is gone stands halted, in the view and in kiln status. Status names
// kiln monitor run, which drops the fix and runs the monitor again, or lands an accepted fix.
func TestCutShortFix(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		accepted bool
		next     string
	}{
		"a fix":                     {next: "next: run kiln monitor run m, which drops the fix"},
		"an accepted fix's landing": {accepted: true, next: "next: run kiln monitor run m, which lands it"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := cutShortFix(t, tc.accepted)
			monitors, err := view{r}.Monitors(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			var status strings.Builder
			if err := r.monitorStatus(t.Context(), &status); err != nil {
				t.Fatal(err)
			}

			got := status.String()
			if !claim.Holds(monitors[0].State == tui.Halted, strings.Contains(got, "m: halted"),
				strings.Contains(got, tc.next)) {
				t.Errorf("the view says %s, and status says\n%s\nwant halted, and %q", monitors[0].State, got,
					tc.next)
			}
		})
	}
}

// cutShortFix is a repository whose monitor m has a fix the book holds building, for a kiln that has exited. The
// developer accepted the fix when accepted is true.
func cutShortFix(t *testing.T, accepted bool) *Repo {
	t.Helper()
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}

	h := gittest.New(t)
	r, repo := historyRepo(t, h)
	config := `{"gate": ["true"], "rounds": 1, "acceptanceTests": "acceptance/{spec}/"}`
	writeAll(t, repo, map[string]string{configFile: config + "\n"})
	writeMonitor(t, repo, "m", map[string]string{"command": "true"})
	h.CommitDir("main", repo)
	err := r.store.update(func(b *book) error {
		b.Specs = []*record{{Name: "m", State: building, Build: "b", Monitor: true, Accepted: accepted,
			PID: dead.Process.Pid}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	at := time.Now().Add(-time.Hour)
	for _, e := range []entry{{Kind: monitorKind, Monitor: "m", Found: foundFix}, {Kind: builtKind, Spec: "m",
		Monitor: "m"}, {Kind: startKind, Role: "build", Session: "s", PID: dead.Process.Pid}} {
		e.Build, e.At = "b", at
		if err := r.store.write(e); err != nil {
			t.Fatal(err)
		}
	}

	return r
}

// valueOf is a reading's value, or ? where kiln could not take it.
func valueOf(v *float64) string {
	if v == nil {
		return "?"
	}

	return fmt.Sprint(*v)
}

// TestViewOpens holds that the view opens a file with the open on kiln's PATH. When open fails, the view's error
// holds open's stderr.
func TestViewOpens(t *testing.T) {
	t.Parallel()
	r, _ := historyRepo(t, gittest.New(t))
	bin := t.TempDir()
	isPath := func(kv string) bool { return strings.HasPrefix(kv, "PATH=") }
	r.env = append(slices.DeleteFunc(slices.Clone(r.env), isPath), "PATH="+bin)
	asked := filepath.Join(bin, "asked")
	script := "#!/bin/sh\necho \"$1\" >>" + asked + "\ncase $1 in *gone*) echo 'no such file' >&2; exit 1 ;; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "open"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	opened := view{r}.Open(t.Context(), "/tmp/after.png")
	failed := view{r}.Open(t.Context(), "/tmp/gone.png")
	got, _ := os.ReadFile(asked)
	if !claim.Holds(opened == nil, string(got) == "/tmp/after.png\n/tmp/gone.png\n", failed != nil &&
		strings.Contains(failed.Error(), "no such file")) {
		t.Errorf("open was asked for %q, and answered %v, then %v; want each path, then what open said", got, opened,
			failed)
	}
}

// TestText holds that the view reads a spec as its build's approval held it. Main edited the spec since, and then
// dropped it. Its amendments follow it.
func TestText(t *testing.T) {
	t.Parallel()
	h := gittest.New(t)
	r, _ := historyRepo(t, h)
	approved := h.CommitFiles(mainBranch, gittest.Files{".kiln/specs/x.md": "# Spec 1: x\n"})
	h.CommitFiles(mainBranch, gittest.Files{".kiln/specs/x.md": "# Spec 1: x\n\nAn edit after the approval.\n"})
	h.CommitRemoved(mainBranch, ".kiln/specs/x.md")
	for amendments, want := range map[string]string{
		"":             "# Spec 1: x\n",
		"# Amendments": "# Spec 1: x\n\n\n---\n\n# Amendments",
	} {
		b := &tui.Build{Spec: "x", Approved: string(approved), Amendments: amendments}
		text, err := view{r}.Text(t.Context(), b)
		if err != nil || text != want {
			t.Errorf("with the amendments %q, the view read %q, %v; want %q", amendments, text, err, want)
		}
	}
}
