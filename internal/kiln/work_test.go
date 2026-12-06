package kiln

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/practices/claim"
)

// TestDueSeats holds which sessions run next, by the build's order, what kiln owes each, and whether a proof stood. The
// verify session runs whenever kiln owes it. Once a proof stands, the code session waits while kiln owes the verify
// session. In turn, it waits for the first proof too.
func TestDueSeats(t *testing.T) {
	for name, tc := range map[string]struct {
		order               order
		code, verify, proof bool
		want                []seatName
	}{
		"alone, owed":                          {order: alone, code: true, want: []seatName{codeSeat}},
		"alone, owed nothing":                  {order: alone},
		"side by side, at the start":           {order: sideBySide, code: true, verify: true, want: []seatName{verifySeat, codeSeat}},
		"side by side, before a proof":         {order: sideBySide, code: true, want: []seatName{codeSeat}},
		"side by side, the verify session's":   {order: sideBySide, code: true, verify: true, proof: true, want: []seatName{verifySeat}},
		"side by side, once the verify answer": {order: sideBySide, code: true, proof: true, want: []seatName{codeSeat}},
		"in turn, at the start":                {order: inTurn, code: true, verify: true, want: []seatName{verifySeat}},
		"in turn, the code waits for a proof":  {order: inTurn, code: true},
		"in turn, once proved":                 {order: inTurn, code: true, proof: true, want: []seatName{codeSeat}},
		"in turn, the verify session first":    {order: inTurn, code: true, verify: true, proof: true, want: []seatName{verifySeat}},
	} {
		t.Run(name, func(t *testing.T) {
			b := &build{order: tc.order}
			for s, owed := range map[seatName]bool{codeSeat: tc.code, verifySeat: tc.verify} {
				if owed {
					owe(&b.rec, s, message{Text: "go on"})
				}
			}

			if tc.proof {
				b.rec.Tested = "proved"
			}

			if got := b.due(); !slices.Equal(got, tc.want) {
				t.Errorf("due names %q, want %q", got, tc.want)
			}
		})
	}
}

// TestProvedThenCode holds what kiln does with a verify session's later commit that changes a path it may not write.
// The commit never joins the work. It goes back to the verify session as a round, with the refusal. A first proof
// does the same. This holds with or without a changed test in the commit, for a spec's verify session and a fix's.
func TestProvedThenCode(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		// given makes the build a fix's, or its spec accepted, when set.
		given func(*build)
		// test is a test the commit changes beside the code, or "".
		test string
		// code is the file off the session's side that the commit changes, doc.go when "".
		code string
	}{
		"a spec's verify session changes code alone":    {},
		"a spec's verify session changes code and test": {test: "uat/x/x_test.go"},
		"a fix's verify session changes code alone":     {given: asFix},
		"a fix's verify session changes code and test":  {given: asFix, test: "x_test.go"},
		"an accepted spec's verify session changes it":  {code: ".kiln/specs/x.md", given: asAccepted},
		"an accepted spec's verify session amends it":   {code: ".kiln/specs/x.amend.md", given: asAccepted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := splitBuild(t, false)
			b.side.acceptance = []string{"uat/x/"}
			if tc.given != nil {
				tc.given(b)
			}

			proved := b.now().Tested
			clone := string(b.r.clone("x", verifyRole))
			code := cmp.Or(tc.code, "doc.go")
			script := "echo 'package x' >" + code
			if tc.test != "" {
				script += " && mkdir -p " + filepath.Dir(tc.test) + " && echo 'package x' >" + tc.test
			}

			shell(t, clone, script)
			stands, err := b.prove(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			refusal := b.verifyGuard().guarded(code)
			owed := b.now().Verify.Owed
			told := len(owed) == 1 && strings.Contains(owed[0].Text, refusal)
			joined, _ := os.ReadFile(b.path(code))
			if !claim.Holds(!stands, b.now().Tested == proved, !strings.Contains(string(joined), "package x"), told,
				refusal != "") {
				t.Errorf("prove answered %v; the proved tests are %s, want %s; the work's %s holds %q. The verify "+
					"session is told %+v, want one message with %q.", stands, b.now().Tested, proved, code, joined,
					owed, refusal)
			}
		})
	}
}

// asFix makes b a fix's build, whose tests are each *_test.go.
func asFix(b *build) {
	b.fix = &fixing{side: side{role: fixRole, tests: []string{"*_test.go"}}}
	b.set(func(r *record) { r.Monitor = true })
}

// asAccepted makes b's spec one the developer accepted, as its proved commit holds it.
func asAccepted(b *build) { b.set(func(r *record) { r.Accepted, r.AcceptedAt = true, r.Tested }) }

// TestRefusedCodeTakenOut holds that a verify session answers a refusal by taking out the refused code. Its commit
// keeps the test it changed beside that code. kiln then proves the commit again, and never stops the build as though
// the session changed nothing.
func TestRefusedCodeTakenOut(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fix  bool
		test string
	}{
		"a spec's verify session": {test: "uat/x/x_test.go"},
		"a fix's verify session":  {fix: true, test: "x_test.go"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, repo := splitBuild(t, false)
			shell(t, repo, `echo '{"gate": ["true"], "rounds": 3}' >.kiln/kiln.json && git commit --quiet -am rounds`)
			b.side.acceptance = []string{"uat/x/"}
			if tc.fix {
				b.fix = &fixing{side: side{role: fixRole, tests: []string{"*_test.go"}}}
				b.set(func(r *record) { r.Monitor = true })
			}

			clone := string(b.r.clone("x", verifyRole))
			shell(t, clone, "echo 'package x' >doc.go && mkdir -p "+filepath.Dir(tc.test)+" && echo 'package x' >"+
				tc.test)
			if _, err := b.prove(t.Context()); err != nil {
				t.Fatal(err)
			}

			b.set(func(r *record) { paid(r, verifySeat, len(r.Verify.Owed)) })
			shell(t, clone, "rm doc.go")
			_, err := b.prove(t.Context())
			if rounds := b.now().Verify.Rounds; !claim.Holds(err == nil, rounds == 2) {
				t.Errorf("once the session took out doc.go, prove answered %v, and the verify session had %d "+
					"rounds; want no error, and a second round", err, rounds)
			}
		})
	}
}

// TestFailedVerifyRun holds that only a verify session's run that ended with a result can answer by changing nothing.
// After a proof that did not stand, a run that failed gets the proof's report again, as its next round. Past the last
// round, the failed run stops the build, like any other setback. A run that answered with no change stops it as
// unproved.
func TestFailedVerifyRun(t *testing.T) {
	t.Parallel()
	const failed = `{"type":"result","is_error":true,"result":"API Error: 500 Internal server error"}`
	for name, tc := range map[string]struct {
		reply  string
		rounds int
		// stops is whether the build stops, and kind the kind of its stop.
		stops bool
		kind  stopKind
	}{
		"a run that failed is told the report again": {reply: failed, rounds: 3},
		"a run that failed in the last round stops":  {reply: failed, rounds: 1, stops: true},
		"a run that answered stops the build": {rounds: 3, stops: true, kind: stopUnproved,
			reply: `{"type":"result","is_error":false,"result":"Main already does it."}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, report := disprovedBuild(t, tc.rounds)
			replies(t, b, tc.reply)
			if _, err := b.tell(t.Context(), []seatName{verifySeat}); err != nil {
				t.Fatal(err)
			}

			_, err := b.prove(t.Context())
			stopped, _ := errors.AsType[*outOfRounds](err)
			var kind stopKind
			if stopped != nil {
				kind = stopped.Kind
			}

			want := message{Text: report.Text, Why: report.Why, Round: 2, Rounds: tc.rounds}
			owed, rounds := b.now().Verify.Owed, b.now().Verify.Rounds
			told := slices.Contains(owed, want) && rounds == 2
			if !claim.Holds((stopped != nil) == tc.stops, kind == tc.kind, told != tc.stops) {
				t.Errorf("after the verify session's run, prove answered %v, and kiln owes the session %+v, with %d "+
					"rounds used. Want a stop: %v, of kind %q; else %+v owed, with 2 rounds used.", err, owed,
					rounds, tc.stops, tc.kind, want)
			}
		})
	}
}

// TestDisprovedAtLastRound holds that a proof that did not stand past the last round still records its commit as
// unproved. A verify session that then changes nothing stops the build as unproved, and its proof's gate never runs
// again.
func TestDisprovedAtLastRound(t *testing.T) {
	t.Parallel()
	b, _ := disprovedBuild(t, 1)
	b.set(func(r *record) { paid(r, verifySeat, len(r.Verify.Owed)) })
	clone := string(b.r.clone("x", verifyRole))
	shell(t, clone, "echo 'package x' >uat/x/y_test.go")
	_, err := b.prove(t.Context())
	if stopped, _ := errors.AsType[*outOfRounds](err); stopped == nil || stopped.Kind == stopUnproved {
		t.Fatalf("a second proof that did not stand, past the last round, answered %v; want a stop of its round", err)
	}

	_, err = b.prove(t.Context())
	if stopped, _ := errors.AsType[*outOfRounds](err); stopped == nil || stopped.Kind != stopUnproved {
		t.Errorf("once the verify session changed nothing after that stop, prove answered %v, and kiln owes it %+v; "+
			"want the build stopped as unproved", err, b.now().Verify.Owed)
	}
}

// TestPassedProofWayOut holds what a proof whose gate passed tells the verify session, where main's code already does
// the work. A spec's verify session changes nothing, which stops the build. A fix's asks for the developer, as its
// contract says, so the developer reads why no test can fail.
func TestPassedProofWayOut(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fix         bool
		want, never string
	}{
		"a spec's verify session changes nothing":       {want: "change nothing", never: "ask for the developer"},
		"a fix's verify session asks for the developer": {fix: true, want: "ask for the developer", never: "change nothing"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := disprovedBuild(t, 3)
			if tc.fix {
				b.fix = &fixing{side: side{role: fixRole, tests: []string{"*_test.go"}}}
				b.job = b.fix
				b.set(func(r *record) { r.Monitor = true })
			}

			b.set(func(r *record) { paid(r, verifySeat, len(r.Verify.Owed)) })
			shell(t, string(b.r.clone("x", verifyRole)), "echo 'package x' >uat/x/y_test.go")
			if _, err := b.prove(t.Context()); err != nil {
				t.Fatal(err)
			}

			owed := b.now().Verify.Owed
			text := ""
			if len(owed) == 1 {
				text = owed[0].Text
			}

			if !claim.Holds(strings.Contains(text, tc.want), !strings.Contains(text, tc.never)) {
				t.Errorf("a proof whose gate passed owes the verify session %+v; want one message that says %q, and "+
					"never %q", owed, tc.want, tc.never)
			}
		})
	}
}

// disprovedBuild is splitBuild's build of x after a proof that did not stand. Its kiln.json limits the build to the
// number in rounds. The verify session's test passes on main's code. It answers the proof's report, which kiln owes
// the session.
func disprovedBuild(t *testing.T, rounds int) (*build, message) {
	b, repo := splitBuild(t, false)
	shell(t, repo, fmt.Sprintf(`echo '{"gate": ["true"], "rounds": %d}' >.kiln/kiln.json && `, rounds)+
		`mkdir -p .kiln/agents && echo 'Write the tests.' >.kiln/agents/verify.md && git add -A && `+
		`git commit --quiet -m rounds`)
	b.set(func(r *record) {
		r.Approved, r.Verify.Session = git.Rev(shell(t, repo, "git rev-parse HEAD")), claude.NewID()
	})

	b.side.acceptance = []string{"uat/x/"}
	shell(t, string(b.r.clone("x", verifyRole)), "mkdir -p uat/x && echo 'package x' >uat/x/x_test.go")
	if _, err := b.prove(t.Context()); err != nil {
		t.Fatal(err)
	}

	owed := b.now().Verify.Owed
	if len(owed) != 1 || owed[0].Round != 1 {
		t.Fatalf("the first proof owes the verify session %+v, want its report as round 1", owed)
	}

	return b, owed[0]
}

// replies makes b's claude a program that prints reply, one line of claude's stream, to each run.
func replies(t *testing.T, b *build, reply string) {
	program := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncat >/dev/null\necho '"+reply+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	b.r.claude = claude.New(claude.Config{Program: program, Sessions: filepath.Join(t.TempDir(), "sessions")})
}

// TestRunToldTwoRounds holds a run told two messages: the audit's findings, then a conflict of round 1. The build
// line of kiln ledger keeps both: the round kiln fire printed, and the findings the audit sent back. kiln status says
// so too.
func TestRunToldTwoRounds(t *testing.T) {
	t.Parallel()
	b, repo := splitBuild(t, false)
	shell(t, repo, `mkdir -p .kiln/agents && echo 'Build it.' >.kiln/agents/build.md && git add -A && `+
		`git commit --quiet -m agent`)
	b.set(func(r *record) {
		r.Approved, r.Code.Session = git.Rev(shell(t, repo, "git rev-parse HEAD")), claude.NewID()
		r.Told = r.Tested
		owe(r, codeSeat, message{Text: "the findings", Why: whyFindings})
		owe(r, codeSeat, message{Text: "the conflict", Why: whyConflict, Round: 1, Rounds: 3})
	})

	b.set(nil, entry{Kind: builtKind, Spec: "x"})
	b.set(nil, entry{Kind: startKind, Role: auditRole, Session: claude.NewID(), Why: whyAudit, Try: 1})
	replies(t, b, `{"type":"result","is_error":false,"result":"done"}`)
	if _, err := b.tell(t.Context(), []seatName{codeSeat}); err != nil {
		t.Fatal(err)
	}

	builds := collect(ledgerLines(t, b.r.store))
	if len(builds) != 1 {
		t.Fatalf("the ledger holds %d builds, want 1", len(builds))
	}

	runs := builds[0].runs
	told := slices.DeleteFunc(slices.Clone(runs), func(r run) bool { return r.role != buildRole })
	line, did := builds[0].printedBuild(), auditDid(true, runs, true)
	if !claim.Holds(len(told) == 1, line.Rounds != nil && *line.Rounds == 1, line.Audits == 1, line.Findings == 1,
		did == "the audit sent findings back") {
		t.Errorf("a run told the findings, then a conflict of round 1 of 3, left %d build runs, a build line of %v "+
			"rounds, %d audits and %d findings, and kiln status says %q; want 1 run, 1 round, 1 audit and 1 finding, "+
			"and that the audit sent findings back", len(told), deref(line.Rounds), line.Audits, line.Findings, did)
	}
}

// TestCutShortRun holds the run after one kiln stopped in round 1. It resumes the session, and is told kiln stopped,
// before the gate's failure it still owes. The ledger says the run started because kiln was interrupted, in round 1.
func TestCutShortRun(t *testing.T) {
	t.Parallel()
	b, repo := splitBuild(t, false)
	shell(t, repo, `mkdir -p .kiln/agents && echo 'Build it.' >.kiln/agents/build.md && git add -A && `+
		`git commit --quiet -m agent`)
	session := claude.NewID()
	b.set(func(r *record) {
		r.Approved, r.Code.Session, r.Code.From = git.Rev(shell(t, repo, "git rev-parse HEAD")), session, new(int64(0))
		r.Told = r.Tested
		owe(r, codeSeat, message{Text: "the gate failed", Why: whyGate, Round: 1, Rounds: 3})
	})

	b.set(nil, entry{Kind: builtKind, Spec: "x"})
	sessions, saw := filepath.Join(t.TempDir(), "sessions"), t.TempDir()
	// The stream holds a line past where the run began, so the run was cut short.
	writeAll(t, sessions, map[string]string{filepath.Join(session, "stream.jsonl"): `{"type":"system"}` + "\n"})
	program := filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >%[1]s/args\ncat >%[1]s/prompt\n"+
		`echo '{"type":"result","is_error":false,"result":"done"}'`+"\n", saw)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	b.r.claude = claude.New(claude.Config{Program: program, Sessions: sessions})
	if _, err := b.tell(t.Context(), []seatName{codeSeat}); err != nil {
		t.Fatal(err)
	}

	args, prompt := readFile(t, saw, "args"), readFile(t, saw, "prompt")
	if !claim.Holds(strings.Contains(args, "--resume "+session),
		strings.HasPrefix(prompt, interrupted+"\n\nthe gate failed")) {
		t.Errorf("the run after kiln stopped ran claude %q, told %q; want it resumed, and told kiln stopped before "+
			"the gate's failure", args, prompt)
	}

	builds := collect(ledgerLines(t, b.r.store))
	runs := slices.DeleteFunc(slices.Clone(builds[0].runs), func(r run) bool { return r.role != buildRole })
	if len(runs) != 1 || runs[0].why != (reason{Why: whyInterrupted, Round: 1, Rounds: 3}) {
		t.Errorf("the ledger holds the build runs %+v; want one, started as interrupted in round 1", runs)
	}
}

// TestLimitResumes holds a run that a usage limit ended. kiln says the build paused, and once the limit resets, it
// resumes the same session, told the limit reset. Nothing else ends the run, and the ledger says why the run started.
func TestLimitResumes(t *testing.T) {
	t.Parallel()
	b, repo, _ := landingBuild(t)
	shell(t, repo, `mkdir -p .kiln/agents && echo 'Build it.' >.kiln/agents/build.md && `+
		`echo 'Write the tests.' >.kiln/agents/verify.md && git add -A && git commit --quiet -m agents`)
	session := claude.NewID()
	b.set(func(r *record) {
		r.Approved, r.Code.Session = git.Rev(shell(t, repo, "git rev-parse HEAD")), session
		owe(r, codeSeat, message{Text: "Build x.", Why: whyFirst})
	})

	b.set(nil, entry{Kind: builtKind, Spec: "x"})
	var said strings.Builder
	b.out, b.side, b.job = &said, &sides{}, specJob{}
	saw := t.TempDir()
	// The first call meets a limit that reset long ago, so the pause ends at once.
	program := filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf("#!/bin/sh\nif [ -e %[1]s/limited ]; then\necho \"$*\" >%[1]s/resumed\ncat >%[1]s/prompt\n"+
		`echo '{"type":"result","is_error":false,"result":"done"}'`+"\nexit 0\nfi\n"+
		"echo \"$*\" >%[1]s/limited\ncat >/dev/null\n"+
		`echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1}}'`+"\n"+
		`echo '{"type":"result","is_error":true,"result":"You hit your limit"}'`+"\nexit 1\n", saw)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	b.r.claude = claude.New(claude.Config{Program: program, Sessions: filepath.Join(t.TempDir(), "sessions")})
	_, err := b.tell(t.Context(), []seatName{codeSeat})
	first, resumed, prompt := readFile(t, saw, "limited"), readFile(t, saw, "resumed"), readFile(t, saw, "prompt")
	if !claim.Holds(err == nil, strings.Contains(first, "--session-id "+session),
		strings.Contains(resumed, "--resume "+session), prompt == limitReset,
		strings.Contains(said.String(), "x: paused for a usage limit until "), b.now().Paused.IsZero()) {
		t.Errorf("the run answered %v, said %q, and left paused until %v; it ran claude %q, then %q, told %q; "+
			"want the same session resumed, told the limit reset", err, said.String(), b.now().Paused, first, resumed,
			prompt)
	}

	builds := collect(ledgerLines(t, b.r.store))
	runs := slices.DeleteFunc(slices.Clone(builds[0].runs), func(r run) bool { return r.role != buildRole })
	if len(runs) != 2 || runs[1].why.Why != whyLimit {
		t.Errorf("the ledger holds the build runs %+v; want 2, the second started after the limit", runs)
	}
}

// TestSaysWhere holds the line that says where each session of a build works. A build alone names its branch and
// worktree. Side by side, the line names the verify session's branch and clone too.
func TestSaysWhere(t *testing.T) {
	t.Parallel()
	r := &Repo{trees: "/cache"}
	for o, want := range map[order]string{
		alone:      "x: building on kiln/x, in /cache/x\n",
		sideBySide: "x: building on kiln/x, in /cache/x, and verifying on kiln/x.verify, in /cache/.verify-x\n",
	} {
		var said strings.Builder
		b := &build{r: r, rec: record{Name: "x"}, tree: r.tree("x"), out: &said, order: o}
		if b.saysWhere(); said.String() != want {
			t.Errorf("in order %d, the build said %q; want %q", o, said.String(), want)
		}
	}
}

// TestTellAtOnce holds that tell runs each seat it names at once. Side by side, each session's run starts before the
// other's ends. Each run here looks 1000 times at most for the other's start.
func TestTellAtOnce(t *testing.T) {
	t.Parallel()
	b, repo := splitBuild(t, false)
	shell(t, repo, `mkdir -p .kiln/agents && echo 'Build it.' >.kiln/agents/build.md && `+
		`echo 'Write the tests.' >.kiln/agents/verify.md && git add -A && git commit --quiet -m agents`)
	b.set(func(r *record) {
		r.Approved = git.Rev(shell(t, repo, "git rev-parse HEAD"))
		r.Code.Session, r.Verify.Session = claude.NewID(), claude.NewID()
		owe(r, codeSeat, message{Text: "go on"})
		owe(r, verifySeat, message{Text: "go on"})
	})

	started, saw := t.TempDir(), t.TempDir()
	program := filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf("#!/bin/sh\ncat >/dev/null\ntouch %[1]s/$$\ni=0\n"+
		"while [ \"$(ls %[1]s | wc -l)\" -lt 2 ] && [ $i -lt 1000 ]; do sleep 0.01; i=$((i+1)); done\n"+
		"ls %[1]s | wc -l | tr -d ' ' >%[2]s/$$\n"+
		`echo '{"type":"result","is_error":false,"result":"done"}'`+"\n", started, saw)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	b.r.claude = claude.New(claude.Config{Program: program, Sessions: filepath.Join(t.TempDir(), "sessions")})
	if _, err := b.tell(t.Context(), []seatName{verifySeat, codeSeat}); err != nil {
		t.Fatal(err)
	}

	runs, err := os.ReadDir(saw)
	if err != nil || len(runs) != 2 {
		t.Fatalf("tell ran %d sessions, %v; want 2", len(runs), err)
	}

	for _, run := range runs {
		if got := strings.TrimSpace(shell(t, saw, "cat "+run.Name())); got != "2" {
			t.Errorf("a run saw %s runs started before it ended; want both", got)
		}
	}
}

// deref is what p points to, or nil.
func deref(p *int) any {
	if p == nil {
		return nil
	}

	return *p
}

// TestHeard holds which code session's reply kiln owes the verify session, whole. It is one whose last line says a
// test cannot hold. Both orders with a verify session owe it.
func TestHeard(t *testing.T) {
	const says = "TestAT1 wants 43, and the spec says 42.\ncannot hold: 1"
	for name, tc := range map[string]struct {
		order order
		seat  seatName
		ended claude.Ended
		heard bool
	}{
		"in turn":                        {order: inTurn, seat: codeSeat, ended: claude.Ended{Text: says}, heard: true},
		"side by side":                   {order: sideBySide, seat: codeSeat, ended: claude.Ended{Text: says}, heard: true},
		"alone":                          {order: alone, seat: codeSeat, ended: claude.Ended{Text: says}},
		"the verify session's own reply": {order: inTurn, seat: verifySeat, ended: claude.Ended{Text: says}},
		"a reply that failed":            {order: inTurn, seat: codeSeat, ended: claude.Ended{Text: says, Failed: true}},
		"a reply that never says it":     {order: inTurn, seat: codeSeat, ended: claude.Ended{Text: "Built x."}},
	} {
		t.Run(name, func(t *testing.T) {
			var want *message
			if tc.heard {
				want = &message{Text: fmt.Sprintf(cannotHold, says), Why: whyCannotHold}
			}

			got := specJob{}.heard(&build{order: tc.order}, tc.seat, tc.ended)
			if !reflect.DeepEqual(got.owed, want) {
				t.Errorf("heard owes the verify session %+v, want %+v", got.owed, want)
			}
		})
	}
}

// TestFixSendsBack holds which reply of a fix's session kiln owes its verify session, whole. A line of it says a
// test cannot hold. A proof stands by then, the fix session has a round left, and the developer has not accepted the
// fix. The reply spends a round, so two sessions that disagree stop.
func TestFixSendsBack(t *testing.T) {
	const says = "TestA wants 43, and the bug says 42.\ncannot hold: TestA"
	proved, limit := record{Tested: "t"}, 2
	for name, tc := range map[string]struct {
		order order
		rec   record
		text  string
		sent  bool
	}{
		"in turn":                             {order: inTurn, rec: proved, text: says, sent: true},
		"side by side":                        {order: sideBySide, rec: proved, text: says, sent: true},
		"with no verify session":              {order: alone, rec: proved, text: says},
		"before a proof stands":               {order: sideBySide, text: says},
		"past the fix session's last round":   {order: inTurn, rec: record{Tested: "t", Code: seat{Rounds: 2}}, text: says},
		"once the developer accepted the fix": {order: inTurn, rec: record{Tested: "t", Accepted: true}, text: says},
		"a reply that never says it":          {order: inTurn, rec: proved, text: "Fixed A."},
	} {
		t.Run(name, func(t *testing.T) {
			b := fixBuild(t, tc.order, tc.rec, limit)
			was := b.rec.Code.Rounds
			endTurn(b, codeSeat, 0, tc.text)
			var want []message
			if tc.sent {
				want = []message{{Text: fmt.Sprintf(fixCannotHold, says), Why: whyCannotHold}}
				was++
			}

			if !reflect.DeepEqual(b.rec.Verify.Owed, want) || b.rec.Code.Rounds != was {
				t.Errorf("kiln owes the verify session %+v, at round %d of the fix session; want %+v, at round %d",
					b.rec.Verify.Owed, b.rec.Code.Rounds, want, was)
			}
		})
	}
}

// TestFixAnswered holds that the verify session's reply to a test sent back goes to the fix session, whole. So that
// session learns why the verify session kept a test. Its reply to any other message goes nowhere.
func TestFixAnswered(t *testing.T) {
	const answers = "TestA wants 42 now."
	for name, tc := range map[string]struct {
		why  string
		told bool
	}{
		"a test sent back":     {why: whyCannotHold, told: true},
		"the audit's findings": {why: whyFindings},
	} {
		t.Run(name, func(t *testing.T) {
			b := fixBuild(t, inTurn, record{Tested: "t", Code: seat{Rounds: 1}}, 2)
			owe(&b.rec, verifySeat, message{Text: "read this", Why: tc.why})
			endTurn(b, verifySeat, 1, answers)
			var want []message
			if tc.told {
				why := reason{Why: whyCannotHold, Round: 1, Rounds: 2}
				want = []message{{Text: fmt.Sprintf(fixAnswered, answers), reason: why}}
			}

			if !reflect.DeepEqual(b.rec.Code.Owed, want) {
				t.Errorf("kiln owes the fix session %+v, want %+v", b.rec.Code.Owed, want)
			}
		})
	}
}

// fixBuild is a monitor's fix in the order o, whose record is rec, with limit rounds for each session.
func fixBuild(t *testing.T, o order, rec record, limit int) *build {
	t.Helper()
	rec.Limit = &limit
	r := &Repo{claude: claude.New(claude.Config{Sessions: t.TempDir()})}
	return &build{r: r, order: o, rec: rec, fix: &fixing{}}
}

// endTurn ends a run of the seat s of b's fix that told n messages, with the reply text.
func endTurn(b *build, s seatName, n int, text string) {
	run := &turn{seat: s, n: n, heard: func(ended claude.Ended) answer { return b.fix.heard(b, s, ended) }}
	run.ends(claude.Ended{Text: text})(&b.rec)
}

// TestLaunchSides holds that both orders with a verify session launch each session alike. Each session gets the same
// guard on what it writes, and the same blinds on what it reads. Those deny the other session's checkout, and kiln's
// checkouts to the sandbox. A build alone gets neither its side nor blinds.
func TestLaunchSides(t *testing.T) {
	t.Parallel()
	r, repo, _ := tendRepo(t, tendConfig)
	approved := git.Rev(shell(t, repo, "git rev-parse main"))
	launched := func(o order, s seatName) claude.Launch {
		t.Helper()
		b := &build{r: r, rec: record{Name: "x", Approved: approved}, tree: r.tree("x"), out: io.Discard, order: o,
			side: &sides{order: o, acceptance: []string{"acceptance/x/"}, helpers: []string{"harness/"}}}
		l, err := specJob{}.launch(t.Context(), b, s, "go on")
		if err != nil {
			t.Fatal(err)
		}

		return claude.Launch{Dir: l.Dir, Hook: l.Hook, DenyRead: l.DenyRead, AllowRead: l.AllowRead, Deny: l.Deny}
	}

	rivals := map[seatName]git.Worktree{codeSeat: r.clone("x", verifyRole), verifySeat: r.tree("x")}
	for _, s := range []seatName{codeSeat, verifySeat} {
		inTurn, sideBySide := launched(inTurn, s), launched(sideBySide, s)
		if !reflect.DeepEqual(inTurn, sideBySide) {
			t.Errorf("the %s session's launch in turn is %+v, and side by side %+v; want them alike", s, inTurn,
				sideBySide)
		}

		blinded := slices.Contains(inTurn.Deny, "Read(/"+string(rivals[s])+"/**)") &&
			slices.Contains(inTurn.DenyRead, r.trees)
		if !claim.Holds(strings.Contains(inTurn.Hook, "--acceptance acceptance/x/"), blinded,
			slices.Equal(inTurn.AllowRead, []string{inTurn.Dir})) {
			t.Errorf("the %s session's launch is %+v; want its side in the hook, and blinds on its reads of %s", s,
				inTurn, rivals[s])
		}
	}

	if a := launched(alone, codeSeat); !claim.Holds(!strings.Contains(a.Hook, "--acceptance"), a.DenyRead == nil) {
		t.Errorf("the launch of a build alone is %+v; want no side and no blinds", a)
	}
}

// TestRevisedSpecOldTests holds a revised spec's build side by side, with two acceptance paths. Before the build
// session's first run, kiln removes what main holds under each from kiln/<name>. The proof records only the test that
// fails on main's code. The join puts the old tests back first. Then the verify session's changed tests merge
// cleanly, and a test it left alone stays.
func TestRevisedSpecOldTests(t *testing.T) {
	t.Parallel()
	b, repo, _ := landingBuild(t)
	// The gate fails TestAT1 while uat/x/a.txt wants 43 and x.txt answers otherwise. TestAT2 passes.
	const gate = `{"gate": ["printf -- '--- PASS: TestAT2 (0.00s)\\n'; if grep -qs 43 uat/x/a.txt && ! grep -qs 43 ` +
		`x.txt; then printf -- '--- FAIL: TestAT1 (0.00s)\\nFAIL\\nFAIL\\texample.com/x\\t0.1s\\n'; exit 1; fi"]}`
	writeAll(t, repo, map[string]string{configFile: gate})
	shell(t, repo, "mkdir -p .kiln/specs uat/x integration/x && echo '# X' >.kiln/specs/x.md && echo 42 >x.txt && "+
		"echo 42 >uat/x/a.txt && echo 7 >uat/x/b.txt && echo 42 >integration/x/a.txt && git add . && "+
		"git commit --quiet -m landed")
	b.side, b.order, b.job = &sides{order: sideBySide, acceptance: []string{"uat/x/", "integration/x/"}}, sideBySide,
		specJob{}
	if err := b.start(t.Context(), *b.side); err != nil {
		t.Fatal(err)
	}

	tree := string(b.tree)
	first := shell(t, tree, "git ls-files")
	if !claim.Holds(b.now().OldTests, strings.Contains(first, "x.txt"), !strings.Contains(first, "uat/"),
		!strings.Contains(first, "integration/")) {
		t.Errorf("the build session's first run starts from\n%s\nwith old tests removed: %v; want x.txt, and no "+
			"file under either acceptance path", first, b.now().OldTests)
	}

	b.set(func(r *record) { paid(r, verifySeat, len(r.Verify.Owed)) })
	shell(t, string(b.r.clone("x", verifyRole)), "echo 43 >uat/x/a.txt && echo 43 >integration/x/a.txt")
	shell(t, tree, "echo 43 >x.txt")
	joined, err := b.prove(t.Context())
	got := shell(t, tree, "cat x.txt uat/x/a.txt uat/x/b.txt integration/x/a.txt")
	if !claim.Holds(err == nil, joined, slices.Equal(b.now().Proved, []string{"TestAT1 (example.com/x)"}),
		got == "43\n43\n7\n43") {
		t.Errorf("the proof and join answered %v, %v, proved %q, and left x.txt and the tests as\n%s\nwant TestAT1 "+
			"alone proved, 43, the verify session's 43 under both paths, and 7", joined, err, b.now().Proved, got)
	}
}

// TestJoinTellsAmendments holds what the build session learns of the verify session's work side by side. Before the
// join, its worktree holds no file or commit of the verify session's clone. The join's note holds the spec with each
// amendment folded in, and the audit reads both sessions' directories. The note holds no spec while the amendments
// stand as the build session was last told them.
func TestJoinTellsAmendments(t *testing.T) {
	t.Parallel()
	b, repo := splitBuild(t, false)
	b.side.acceptance = []string{"acceptance/x/"}
	// The gate fails TestAT1 while acceptance/x/a.txt exists, and x.txt does not answer 42.
	const gate = `{"gate": ["if test -f acceptance/x/a.txt && ! grep -qs 42 x.txt; then ` +
		`printf -- '--- FAIL: TestAT1 (0.00s)\\nFAIL\\nFAIL\\texample.com/x\\t0.1s\\n'; exit 1; fi"]}`
	const spec = "### 1. X answers\n\n- **Given**: nothing.\n- **When**: X is called.\n- **Then**: it answers 42.\n"
	writeAll(t, repo, map[string]string{configFile: gate, ".kiln/specs/x.md": spec})
	shell(t, repo, "git add . && git commit --quiet -m spec")
	main := git.Rev(shell(t, repo, "git rev-parse main"))
	tree := string(b.tree)
	shell(t, tree, "git reset --quiet --hard main")
	b.set(func(r *record) { r.Approved, r.Tested = main, main })

	clone := string(b.r.clone("x", verifyRole))
	shell(t, clone, "git pull --quiet --ff-only "+repo+" main")
	const amendment = "## Acceptance test 1: X answers\n\n### Old\n\n- **Then**: it answers 42.\n\n### New\n\n" +
		"- **Then**: it answers 42, or more.\n\n### Reason\n\nA larger answer serves too.\n"
	writeAll(t, clone, map[string]string{"acceptance/x/a.txt": "42\n", ".kiln/specs/x.amend.md": amendment})
	shell(t, clone, "git add . && git commit --quiet -m 'tests of x'")
	seen := shell(t, tree, "git ls-files --cached --others && git log --all --format=%s")
	if strings.Contains(seen, "a.txt") || strings.Contains(seen, "tests of x") {
		t.Fatalf("before the join, the build session's worktree shows\n%s\nwant none of the verify session's work",
			seen)
	}

	b.set(func(r *record) { paid(r, verifySeat, len(r.Verify.Owed)) })
	shell(t, tree, "echo 42 >x.txt")
	if joined, err := b.prove(t.Context()); err != nil || !joined {
		t.Fatalf("the proof and join answered %v, %v; want a join", joined, err)
	}

	note, held, err := b.joined(t.Context(), b.now())
	amended := strings.Contains(note, "The spec now reads:\n\n### 1. X answers")
	if !claim.Holds(err == nil, held, strings.Contains(note, "acceptance/x/a.txt"), amended,
		strings.Contains(note, "it answers 42, or more.")) {
		t.Errorf("the join's note is %q, held %v, %v; want the joined test and the amended spec", note, held, err)
	}

	if _, dirs, _, err := b.changedFiles(t.Context()); err != nil || fmt.Sprint(dirs) != "[. acceptance/x]" {
		t.Errorf("after the join, the audit reads %v, %v; want both sessions' directories, [. acceptance/x]", dirs, err)
	}

	b.set(func(r *record) { r.Told = r.Tested })
	shell(t, clone, "echo 43 >acceptance/x/a.txt && git commit --quiet -am again")
	b.set(func(r *record) { paid(r, verifySeat, len(r.Verify.Owed)) })
	if _, err := b.prove(t.Context()); err != nil {
		t.Fatal(err)
	}

	note, _, err = b.joined(t.Context(), b.now())
	if err != nil || strings.Contains(note, "The spec now reads") {
		t.Errorf("a join that amends nothing new notes %q, %v; want no spec", note, err)
	}
}
