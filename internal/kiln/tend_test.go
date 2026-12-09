package kiln

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/gittest"
	"github.com/fwilkerson/practices/claim"
)

// standIn stands in for claude in a kiln tend. Called with -p, it is a headless session, a fix or a resumed build. It
// keeps its prompt in DIR/resumed-<session>, where <session> is empty for a new session, and ends its turn. Any other
// call is the tend session. It adds its directory to DIR/opened, keeps its first message in DIR/prompt, and writes
// DIR/note into the note's path. It waits for DIR/go, once it wrote DIR/started, when DIR/wait is there. It runs
// DIR/repair with sh, where the session runs, when that file is there. It exits with DIR/exit's code, or 0.
const standIn = `#!/bin/sh
case " $* " in
*" -p "*)
	session=$(printf '%s\n' "$@" | sed -n '/^--resume$/{n;p;}')
	cat >>DIR/resumed-$session
	echo '{"type":"result","is_error":false,"result":"Done.","num_turns":1}'
	exit 0;;
esac
pwd -P >>DIR/opened
for a; do last=$a; done
printf '%s' "$last" >DIR/prompt
note=$(printf '%s\n' "$last" | sed -n 's/^A note for the build: //p')
[ -n "$note" ] && [ -e DIR/note ] && cp DIR/note "$note"
if [ -e DIR/wait ]; then
	touch DIR/started
	while [ ! -e DIR/go ]; do sleep 0.05; done
fi
[ -e DIR/repair ] && sh DIR/repair
exit $(cat DIR/exit 2>/dev/null || echo 0)
`

// tendRepo is a repository whose main holds config as kiln.json, and the build and verify agents. It holds a
// monitor m that fixes with a command, and a monitor w that watches a gauge. Its claude is standIn, whose files are
// in the directory answered.
func tendRepo(t *testing.T, config string) (r *Repo, repo, dir string) {
	t.Helper()
	r, repo = scratchRepo(t)
	writeTended(t, repo, config)
	shell(t, repo, "git add . && git commit --quiet -m start")
	return r, repo, tendClaude(t, r)
}

// tendHistory is tendRepo with tendConfig, on gittest's History h.
func tendHistory(t *testing.T, h *gittest.History) (r *Repo, dir string) {
	t.Helper()
	r, repo := historyRepo(t, h)
	writeTended(t, repo, tendConfig)
	h.CommitDir("main", repo)
	return r, tendClaude(t, r)
}

// writeTended writes into repo the files tendRepo commits, with config as kiln.json.
func writeTended(t *testing.T, repo, config string) {
	t.Helper()
	writeAll(t, repo, map[string]string{configFile: config, agentFile(buildRole): "Build it.\n",
		agentFile(verifyRole): "Test it.\n"})
	writeMonitor(t, repo, "m", map[string]string{"command": "true"})
	writeMonitor(t, repo, "w", map[string]string{"gauge": "echo 70", "monitor.json": `{"atLeast": 80}`})
}

// tendClaude makes r's claude standIn, and answers the directory of standIn's files.
func tendClaude(t *testing.T, r *Repo) (dir string) {
	t.Helper()
	dir = t.TempDir()
	program := filepath.Join(dir, "claude")
	if err := os.WriteFile(program, []byte(strings.ReplaceAll(standIn, "DIR", dir)), 0o700); err != nil {
		t.Fatal(err)
	}

	r.claude = claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: filepath.Join(dir, "sessions")})
	return dir
}

const tendConfig = `{"gate": ["true"], "rounds": 1, "acceptanceTests": "acceptance/{spec}/"}`

// given puts recs in r's book, and writes entries to its ledger. Each session a record names has begun: its stream
// holds a line, as a session that ran prints one.
func given(t *testing.T, r *Repo, recs []*record, entries []entry) {
	t.Helper()
	if err := r.store.update(func(b *book) error { b.Specs = recs; return nil }); err != nil {
		t.Fatal(err)
	}

	for _, rec := range recs {
		for _, session := range []string{rec.Code.Session, rec.Verify.Session} {
			if session == "" {
				continue
			}

			writeAll(t, r.claude.Dir(session), map[string]string{"stream.jsonl": `{"type":"system"}` + "\n"})
		}
	}

	for _, e := range entries {
		if err := r.store.write(e); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTendMessage holds the tend session's first message, for a spec or a monitor in each state the table names. kiln
// tend opens one interactive session, in the developer's checkout. A session that exits non-zero fails kiln tend, and
// nothing goes on.
func TestTendMessage(t *testing.T) {
	t.Parallel()
	fixLine := func(build string) entry { return entry{Kind: monitorKind, Monitor: "m", Found: foundFix, Build: build} }
	for name, tc := range map[string]struct {
		name    Spec
		recs    []*record
		entries []entry
		// tree makes the worktree of name's work. later holds the files main gains after the start.
		tree       bool
		later      map[string]string
		want, lack []string
	}{
		"a monitor whose session failed": {name: "m",
			entries: []entry{fixLine("b1"), {Kind: outcomeKind, Build: "b1", Outcome: outFailed, Summary: "Not logged in"}},
			want:    []string{"The monitor m: session failed\nNot logged in\nIts directory: .kiln/monitors/m/\n"},
			lack:    []string{"A note for the build", "Its sessions"}},
		"a monitor whose fix stopped": {name: "m", tree: true,
			recs: []*record{{Name: "m", State: stopped, Monitor: true, Build: "b2", Code: seat{Session: "s2"}}},
			entries: []entry{fixLine("b2"), {Kind: outcomeKind, Build: "b2", Outcome: outStopped, Summary: "3 updates",
				Report: "the gate failed"}},
			want: []string{"The monitor m: stopped\n3 updates\nthe gate failed\nIts work: kiln/m, in ",
				"Its sessions: fix s2, in "}},
		"a monitor that couldn't run, and is held": {name: "m",
			entries: []entry{{Kind: monitorKind, Monitor: "m", Found: foundCouldNot, Summary: "check: exit 2"},
				{Kind: monitorKind, Monitor: "m", Found: foundHeld, Past: true, Summary: "past the timeout"}},
			want: []string{"The monitor m: held\npast the timeout\n"}},
		"a monitor whose fix needs you, held since": {name: "m",
			entries: []entry{{Kind: monitorKind, Monitor: "m", Found: foundFix, Build: "b3", Summary: "it logged"}, {Kind: outcomeKind, Build: "b3", Outcome: outNeedsYou, Summary: "look",
				Report: "the report"}, {Kind: monitorKind, Monitor: "m", Found: foundHeld}},
			want: []string{"The monitor m: needs you\nit logged\nlook\nthe report\nIts directory: .kiln/monitors/m/\n"}},
		"a monitor that needs you, under a kiln.json kiln refuses": {name: "m", later: map[string]string{configFile: `{"gate": [`},
			entries: []entry{{Kind: monitorKind, Monitor: "m", Found: outNeedsYou, Summary: "m: 70"}},
			want:    []string{"The monitor m: refused\nkiln could not read the monitors at main's tip: ", "kiln.json"}},
		"a monitor kiln refuses at main's tip": {name: "m", later: map[string]string{monitorsDir + "/m/README.md": "m"},
			want: []string{"The monitor m: refused\n", "holds README.md, a file kiln does not read"}},
		"a watching monitor that needs you": {name: "w",
			entries: []entry{{Kind: monitorKind, Monitor: "w", Found: outNeedsYou, Summary: "w: 70, line ≥ 80, crossed"}},
			want:    []string{"The monitor w: needs you\nw: 70, line ≥ 80, crossed\nIts directory: .kiln/monitors/w/"}},
		"a spec whose build stopped": {name: "x", tree: true,
			recs: []*record{{Name: "x", State: stopped, Code: seat{Session: "s6"},
				Why: "the gate still failed after its last round:\nFAIL", Failing: []string{"TestAT1 (example.com/x)"}}},
			want: []string{"The spec x: stopped\nthe gate still failed after its last round:\nFAIL\nfailing: TestAT1 " +
				"(example.com/x)\nIts work: kiln/x, in ", "\nIts sessions: build s6, in ", "\nA note for the build: "}},
		"a stopped landing of accepted amendments": {name: "x",
			recs: []*record{{Name: "x", State: stopped, Accepted: true, Code: seat{Session: "s4"},
				Why: "the gate still failed after its last round:\nFAIL", Failing: []string{"TestAT1"}}},
			want: []string{"The spec x: stopped, landing accepted amendments\nthe gate still failed after its last " +
				"round:\nFAIL\nfailing: TestAT1\nIts sessions: build s4, in "},
			lack: []string{"A note for the build", "Its directory", "Its work"}},
		"a build in build-and-verify that stopped": {name: "x",
			recs: []*record{{Name: "x", State: stopped, Code: seat{Session: "s5"}, Verify: seat{Session: "v5"}, Why: couldNotGoOn + "no disk",
				Kind: stopKiln}},
			want: []string{"The spec x: stopped\n" + couldNotGoOn + "no disk\nIts sessions: build s5, in ",
				"/x; verify v5, in ", "/.verify-x\nA note for the build: "}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, repo, dir := tendRepo(t, tendConfig)
			given(t, r, tc.recs, tc.entries)
			if len(tc.later) > 0 {
				writeAll(t, repo, tc.later)
				shell(t, repo, "git add -A && git commit --quiet -m later")
			}

			if tc.tree {
				if err := os.MkdirAll(string(r.tree(tc.name)), 0o700); err != nil {
					t.Fatal(err)
				}
			}

			writeAll(t, dir, map[string]string{"exit": "1"})
			err := r.Tend(t.Context(), tc.name, Terminal{Out: io.Discard, Err: io.Discard})
			prompt, _ := os.ReadFile(filepath.Join(dir, "prompt"))
			opened, _ := os.ReadFile(filepath.Join(dir, "opened"))
			checkout, _ := filepath.EvalSymlinks(repo)
			if !claim.Holds(err != nil, string(opened) == checkout+"\n") {
				t.Errorf("kiln tend of a session that exited 1 answered %v, and opened interactive sessions in %q; "+
					"want an error, and one session, in %s", err, opened, checkout)
			}

			wantHolds(t, string(prompt), tc.want, tc.lack)
		})
	}
}

// TestTendRefuses holds what kiln tend refuses, with no session. It refuses a name that waits on no repair, and one
// another kiln tend is at work on. Each refusal starts with the name, and says where it stands.
func TestTendRefuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		name    Spec
		recs    []*record
		entries []entry
		// tending holds the name's lock of kiln tend.
		tending bool
		says    string
	}{
		"a healthy monitor": {name: "m", entries: []entry{{Kind: monitorKind, Monitor: "m", Found: foundHealthy}},
			says: "m: it is healthy, and waits on no repair"},
		"a monitor that never ran": {name: "m", says: "m: it is never run"},
		"no spec or monitor":       {name: "y", says: "y: kiln holds no record of it"},
		"a spec waiting for UAT": {name: "x", recs: []*record{{Name: "x", State: landed, LandedAt: "1a2b3c4d5e6f7"}},
			says: "x: it is waiting for UAT; next: read it with git show 1a2b3c4d5e6f, then run kiln accept x"},
		"a stopped spec another kiln tend is at work on": {name: "x", recs: []*record{{Name: "x", State: stopped}},
			tending: true, says: "x: a kiln tend is at work on it"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, dir := tendHistory(t, gittest.New(t))
			given(t, r, tc.recs, tc.entries)
			if tc.tending {
				unlock, err := r.lockTend(tc.name)
				if err != nil {
					t.Fatal(err)
				}

				defer unlock()
			}

			err := r.Tend(t.Context(), tc.name, Terminal{Out: io.Discard, Err: io.Discard})
			_, started := os.Stat(filepath.Join(dir, "prompt"))
			if !claim.Holds(errors.Is(err, errRefused), strings.Contains(fmt.Sprint(err), tc.says), started != nil) {
				t.Errorf("kiln tend answered %v, and started a session: %v; want a refusal that says %q, and none",
					err, started == nil, tc.says)
			}
		})
	}
}

// TestTendLanded holds kiln tend --landed: it takes a spec's stopped build alone. It takes it once main shows its
// work under the spec's acceptance paths. Then the spec waits for UAT, at main's tip, and its worktree and branch are
// gone.
func TestTendLanded(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		rec  record
		work string
		says string
	}{
		"a spec waiting for UAT": {rec: record{State: landed},
			says: "it is waiting for UAT, and kiln tend --landed takes a spec's stopped build"},
		"a stopped landing": {rec: record{State: stopped, Accepted: true}, says: "which kiln accept x lands again"},
		"work main does not show": {rec: record{State: stopped}, work: "mkdir src && echo 42 >src/x.txt",
			says: "main changed nothing under acceptance/x/ since"},
		"work main shows": {rec: record{State: stopped},
			work: "mkdir -p src acceptance/x && echo 42 >src/x.txt && echo t >acceptance/x/t.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, repo, _ := tendRepo(t, tendConfig)
			approved := git.Rev(shell(t, repo, "git rev-parse main"))
			tc.rec.Name, tc.rec.Approved, tc.rec.Build = "x", approved, "b1"
			given(t, r, []*record{&tc.rec}, nil)
			if err := r.git.Checkout(t.Context(), r.tree("x"), Spec("x").branch(), approved); err != nil {
				t.Fatal(err)
			}

			if tc.work != "" {
				shell(t, repo, tc.work+" && git add . && git commit --quiet -m work")
			}

			err := r.TendLanded(t.Context(), "x", io.Discard)
			k, _ := r.store.read()
			if tc.says != "" {
				wantRefusal(t, err, tc.says)
				return
			}

			main := git.Rev(shell(t, repo, "git rev-parse main"))
			_, treeErr := os.Stat(string(r.tree("x")))
			branches := shell(t, repo, "git branch --list 'kiln/*'")
			rec := k.find("x")
			if !claim.Holds(err == nil, rec.State == landed, rec.LandedAt == main, os.IsNotExist(treeErr),
				branches == "") {
				t.Errorf("kiln tend --landed answered %v, and left %+v, its worktree there: %v, and the branches %q; "+
					"want it landed at %s", err, rec, treeErr == nil, branches, main)
			}
		})
	}
}

// TestTendGoesOn holds that an interrupt while the tend session runs is the developer's, and leaves the build to go
// on. kiln resumes the build's own session alone, with the note. Its work gates and lands with the commit main
// gained meanwhile.
func TestTendGoesOn(t *testing.T) {
	t.Parallel()
	// The gate passes only on work that holds main's fix, which main gains while the tend session runs.
	r, repo, dir := tendRepo(t, `{"gate": ["test -e base.txt"], "rounds": 1, "acceptanceTests": "acceptance/{spec}/"}`)
	approved := git.Rev(shell(t, repo, "git rev-parse main"))
	if err := r.git.Checkout(t.Context(), r.tree("x"), Spec("x").branch(), approved); err != nil {
		t.Fatal(err)
	}

	shell(t, string(r.tree("x")), "echo 42 >x.txt && git add x.txt && git commit --quiet -m work")
	head := git.Rev(shell(t, string(r.tree("x")), "git rev-parse HEAD"))
	session := claude.NewID()
	given(t, r, []*record{{Name: "x", State: stopped, Approved: approved, Build: "b1", Code: seat{Session: session, Rounds: 1},
		Audited: head, Limit: new(1), Why: "the gate still failed after its last round:\nFAIL"}}, nil)
	writeAll(t, dir, map[string]string{"wait": "", "note": "use 42"})
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		for !exists(filepath.Join(dir, "started")) {
			time.Sleep(10 * time.Millisecond)
		}

		cancel()
		shell(t, repo, "echo 41 >base.txt && git add base.txt && git commit --quiet -m fix")
		writeAll(t, dir, map[string]string{"go": ""})
	}()

	err := r.Tend(ctx, "x", Terminal{Out: io.Discard, Err: io.Discard})
	resumed, _ := os.ReadFile(filepath.Join(dir, "resumed-"+session))
	// standIn keeps a headless call with no --resume in resumed-, a session started anew.
	calls, _ := filepath.Glob(filepath.Join(dir, "resumed-*"))
	k, _ := r.store.read()
	main := git.Rev(shell(t, repo, "git rev-parse main"))
	both := shell(t, repo, "git ls-tree -r --name-only main -- x.txt base.txt")
	rec := k.find("x")
	if !claim.Holds(err == nil, rec != nil && rec.State == landed, rec != nil && rec.LandedAt == main,
		strings.Contains(string(resumed), "use 42"), strings.Contains(string(resumed), "the gate still failed"),
		len(calls) == 1, both == "base.txt\nx.txt") {
		t.Errorf("kiln tend answered %v, and left %+v, main holding %q; it ran the sessions %q; the build session "+
			"was told %q; want it landed at %s with both files, the build's session alone told why it stopped and "+
			"the note", err, rec, both, calls, resumed, main)
	}
}

// TestTendLandedBySession holds kiln tend once its session ran kiln tend --landed. kiln goes on with nothing: it
// resumes no session of the build, and says the spec waits for UAT.
func TestTendLandedBySession(t *testing.T) {
	t.Parallel()
	r, repo, dir := tendRepo(t, tendConfig)
	approved := git.Rev(shell(t, repo, "git rev-parse main"))
	if err := r.git.Checkout(t.Context(), r.tree("x"), Spec("x").branch(), approved); err != nil {
		t.Fatal(err)
	}

	session := claude.NewID()
	given(t, r, []*record{{Name: "x", State: stopped, Approved: approved, Build: "b1", Code: seat{Session: session, Rounds: 1},
		Limit: new(1), Why: "the gate still failed after its last round:\nFAIL"}}, nil)
	shell(t, repo, "mkdir -p acceptance/x && echo t >acceptance/x/t.txt && git add . && git commit --quiet -m work")
	writeAll(t, dir, map[string]string{"wait": ""})
	byHand := make(chan error, 2)
	go func() {
		for !exists(filepath.Join(dir, "started")) {
			time.Sleep(10 * time.Millisecond)
		}

		byHand <- r.TendLanded(context.WithoutCancel(t.Context()), "x", io.Discard)
		byHand <- os.WriteFile(filepath.Join(dir, "go"), nil, 0o600)
	}()

	var out strings.Builder
	err := r.Tend(t.Context(), "x", Terminal{Out: &out, Err: io.Discard})
	resumed, _ := filepath.Glob(filepath.Join(dir, "resumed-*"))
	k, _ := r.store.read()
	rec := k.find("x")
	if !claim.Holds(err == nil, errors.Join(<-byHand, <-byHand) == nil, rec.State == landed, len(resumed) == 0,
		strings.Contains(out.String(), "x: it is waiting for UAT")) {
		t.Errorf("kiln tend answered %v, said %q, and left %+v; resumed %q; want the session's landing kept, and "+
			"no session resumed", err, &out, rec, resumed)
	}
}

// TestTendGoesOnSplit holds kiln tend of a stopped build in build-and-verify. kiln resumes both of its sessions, and
// starts none anew. Each is told why the build stopped, and the note. The work of both lands, with what main gained.
func TestTendGoesOnSplit(t *testing.T) {
	t.Parallel()
	// The gate passes only on work that holds main's fix, which main gains once the build stopped.
	r, repo, dir := tendRepo(t, `{"gate": ["test -e fix.txt"], "rounds": 1, "workflow": "build-and-verify", `+
		`"acceptanceTests": "acceptance/{spec}/"}`)
	approved := git.Rev(shell(t, repo, "git rev-parse main"))
	builder, verifier := claude.NewID(), claude.NewID()
	rec := record{Name: "x", State: stopped, Approved: approved, Build: "b1", Code: seat{Session: builder, Rounds: 1},
		Verify: seat{Session: verifier}, Audited: approved, Limit: new(1),
		Why: "the gate still failed after its last round:\nFAIL"}
	b := &build{r: r, rec: rec, tree: r.tree("x"), out: io.Discard, order: sideBySide}
	if err := errors.Join(b.checkoutMain(t.Context()), b.cloneVerify(t.Context())); err != nil {
		t.Fatal(err)
	}

	shell(t, string(r.tree("x")), "echo 42 >x.txt && git add . && git commit --quiet -m code")
	shell(t, string(r.clone("x", verifyRole)),
		"mkdir -p acceptance/x && echo t >acceptance/x/t.txt && git add . && git commit --quiet -m tests")
	// The build stopped once the tests were proved, at the gate of the joined work.
	tested, err := b.verifyWork(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	rec.Tested = tested
	given(t, r, []*record{&rec}, nil)
	shell(t, repo, "echo fixed >fix.txt && git add fix.txt && git commit --quiet -m fix")
	writeAll(t, dir, map[string]string{"note": "use 42"})
	err = r.Tend(t.Context(), "x", Terminal{Out: io.Discard, Err: io.Discard})
	k, _ := r.store.read()
	main := git.Rev(shell(t, repo, "git rev-parse main"))
	landedBoth := shell(t, repo, "git ls-tree -r --name-only main -- x.txt acceptance/x fix.txt")
	now := k.find("x")
	if !claim.Holds(err == nil, now != nil && now.State == landed, now != nil && now.LandedAt == main,
		landedBoth == "acceptance/x/t.txt\nfix.txt\nx.txt") {
		t.Errorf("kiln tend answered %v, and left %+v, main holding %q; want both sides landed at %s", err, now,
			landedBoth, main)
	}

	for _, session := range []string{builder, verifier} {
		told, _ := os.ReadFile(filepath.Join(dir, "resumed-"+session))
		if !claim.Holds(strings.Contains(string(told), "use 42"),
			strings.Contains(string(told), "the gate still failed")) {
			t.Errorf("session %s was told %q; want why the build stopped, and the note", session, told)
		}
	}

	// standIn keeps a headless call with no --resume in resumed-, a session started anew.
	if resumed, _ := filepath.Glob(filepath.Join(dir, "resumed-*")); len(resumed) != 2 {
		t.Errorf("kiln ran the headless sessions %q; want the build's own 2", resumed)
	}
}

// wantRefusal holds that err is a refusal whose text contains says.
func wantRefusal(t *testing.T, err error, says string) {
	t.Helper()
	if !claim.Holds(errors.Is(err, errRefused), strings.Contains(fmt.Sprint(err), says)) {
		t.Errorf("answered %v; want a refusal that says %q", err, says)
	}
}

// exists is whether a file is at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// TestSplitOwed holds that a tend session's owed message goes to both sessions of a split build, once each.
// Then the record owes neither anything.
func TestSplitOwed(t *testing.T) {
	t.Parallel()
	r, repo, dir := tendRepo(t, `{"gate": ["true"], "rounds": 1, "workflow": "build-and-verify", `+
		`"acceptanceTests": "acceptance/{spec}/"}`)
	approved := git.Rev(shell(t, repo, "git rev-parse main"))
	builder, verifier := claude.NewID(), claude.NewID()
	rec := record{Name: "x", State: stopped, Approved: approved, Build: "b1", Code: seat{Session: builder},
		Verify: seat{Session: verifier}, Why: "OWED"}
	given(t, r, []*record{&rec}, nil)
	if err := r.store.update(func(k *book) error { return k.resume("x", "") }); err != nil {
		t.Fatal(err)
	}

	k, _ := r.store.read()
	b := &build{r: r, rec: *k.find("x"), tree: r.tree("x"), out: io.Discard, order: sideBySide}
	if err := errors.Join(b.checkoutMain(t.Context()), b.cloneVerify(t.Context())); err != nil {
		t.Fatal(err)
	}

	if err := b.goOn(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, err := b.tell(t.Context(), b.due()); err != nil {
		t.Fatal(err)
	}

	for _, session := range []string{builder, verifier} {
		told, _ := os.ReadFile(filepath.Join(dir, "resumed-"+session))
		if strings.Count(string(told), "OWED") != 1 {
			t.Errorf("session %s was told %q; want the owed message once", session, told)
		}
	}

	if b.owesAny() {
		t.Errorf("the record still owes %+v and %+v", b.now().Code.Owed, b.now().Verify.Owed)
	}
}

// TestTendRunsMonitorAgain holds kiln tend of a monitor that needs the developer, whose session repairs its check
// on main. Once the session exits, kiln runs the monitor again, which finds nothing to fix and starts no fix. kiln
// status then shows the monitor healthy, and a second kiln tend refuses it with no session.
func TestTendRunsMonitorAgain(t *testing.T) {
	t.Parallel()
	r, repo, dir := tendRepo(t, tendConfig)
	writeMonitor(t, repo, "notes", map[string]string{"agent.md": "Mark each note done.\n",
		"check": `echo '{"fix": true, "summary": "a note waits to be done"}'`})
	shell(t, repo, "git add . && git commit --quiet -m notes")
	given(t, r, nil, []entry{
		{Kind: monitorKind, Monitor: "notes", Found: foundFix, Build: "b", Summary: "a note waits", At: time.Now()},
		{Kind: outcomeKind, Build: "b", Outcome: outNeedsYou, Summary: "the check is wrong", At: time.Now()},
	})
	writeAll(t, dir, map[string]string{"repair": `echo "echo '{\"fix\": false, \"summary\": \"done\"}'" ` +
		`>.kiln/monitors/notes/check && git commit --quiet -am repair`})
	var tended, status strings.Builder
	err := r.Tend(t.Context(), "notes", Terminal{Out: &tended, Err: io.Discard})
	fixes, _ := filepath.Glob(filepath.Join(dir, "resumed-*"))
	statusErr := r.Status(t.Context(), &status)
	if err := os.Remove(filepath.Join(dir, "prompt")); err != nil {
		t.Fatal(err)
	}

	again := r.Tend(t.Context(), "notes", Terminal{Out: io.Discard, Err: io.Discard})
	_, opened := os.Stat(filepath.Join(dir, "prompt"))
	if !claim.Holds(err == nil, strings.Contains("\n"+tended.String(), "\nnotes: healthy"), len(fixes) == 0,
		statusErr == nil, strings.Contains("\n"+status.String(), "\nnotes: healthy"),
		!strings.Contains(status.String(), "needs you"), errors.Is(again, errRefused),
		strings.Contains(fmt.Sprint(again), "notes: it is healthy"), opened != nil) {
		t.Errorf("kiln tend answered %v, and said:\n%s\nfix sessions %q. kiln status answered %v, and said:\n%s\n"+
			"a second kiln tend answered %v, and opened a session: %v; want notes healthy with no fix, and the "+
			"second tend refused with no session", err, &tended, fixes, statusErr, &status, again, opened == nil)
	}
}

// TestMonitorRunLeftFix holds what kiln monitor run does with a monitor's fix an earlier kiln left. It skips a
// monitor a kiln tend is at work on. A run that finds nothing to fix drops the monitor's stopped fix, with its
// worktree. A fix a kiln cut short, left building, is dropped before the monitor's check runs again.
func TestMonitorRunLeftFix(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		state   state
		tending bool
		says    string
		kept    bool
	}{
		"a monitor a kiln tend is at work on is skipped": {state: stopped, tending: true, kept: true,
			says: "c: skipped, since a kiln tend is at work on it"},
		"a healthy run drops a stopped fix": {state: stopped, says: "c: dropped its stopped fix"},
		"a fix a kiln cut short is dropped, and the check runs again": {state: building,
			says: "c: dropped its fix, which a kiln cut short\nc: healthy"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, repo, _ := tendRepo(t, tendConfig)
			writeMonitor(t, repo, "c", map[string]string{"command": "true",
				"check": `echo '{"fix": false, "summary": "fine"}'`})
			shell(t, repo, "git add . && git commit --quiet -m c")
			main := git.Rev(shell(t, repo, "git rev-parse main"))
			given(t, r, []*record{{Name: "c", State: tc.state, Monitor: true, Build: "b1", Approved: main}}, nil)
			if err := r.git.Checkout(t.Context(), r.tree("c"), Spec("c").branch(), main); err != nil {
				t.Fatal(err)
			}

			if tc.tending {
				unlock, err := r.lockTend("c")
				if err != nil {
					t.Fatal(err)
				}

				defer unlock()
			}

			var out strings.Builder
			err := r.MonitorRun(t.Context(), "c", &out)
			k, _ := r.store.read()
			kept := k.find("c") != nil && exists(string(r.tree("c")))
			if !claim.Holds(err == nil, strings.Contains(out.String(), tc.says), kept == tc.kept) {
				t.Errorf("kiln monitor run answered %v, and said\n%s\nkept the fix %v; want it to say %q, and keep "+
					"it %v", err, &out, kept, tc.says, tc.kept)
			}
		})
	}
}

// TestTendLandsAcceptedFix holds kiln tend of a monitor's accepted fix, whose landing stopped on a gate that fails at
// main. Once the session makes the gate pass on main, kiln lands the fix again, as kiln accept would.
func TestTendLandsAcceptedFix(t *testing.T) {
	t.Parallel()
	r, repo, dir := tendRepo(t, `{"gate": ["test ! -f broken"], "rounds": 1, "acceptanceTests": "acceptance/{spec}/"}`)
	writeMonitor(t, repo, "docs", map[string]string{commandScript: "echo 'the docs, brought up to date' >docs.txt\n",
		"monitor.json": `{"hours": 168, "mustAccept": true}`})
	shell(t, repo, "git add . && git commit --quiet -m docs")
	var out, waits, stopped, landed strings.Builder
	if err := r.MonitorRun(t.Context(), "docs", &out); err != nil {
		t.Fatalf("kiln monitor run answered %v, and said\n%s", err, &out)
	}

	waitsErr := r.Status(t.Context(), &waits)
	shell(t, repo, "touch broken && git add broken && git commit --quiet -m 'break the gate'")
	acceptErr := r.Accept(t.Context(), "docs", &out)
	stoppedErr := r.Status(t.Context(), &stopped)
	early := shell(t, repo, "git log --format=%H main -- docs.txt")
	if !claim.Holds(waitsErr == nil, strings.Contains(waits.String(), "docs: waiting on the developer"),
		acceptErr != nil, stoppedErr == nil, strings.Contains("\n"+stopped.String(), "\ndocs: stopped"), early == "") {
		t.Fatalf("kiln status said\n%s\nkiln accept answered %v, then kiln status said\n%s\nmain's docs.txt came "+
			"from %q; want the fix waiting, then stopped, with no docs.txt on main", &waits, acceptErr, &stopped, early)
	}

	writeAll(t, dir, map[string]string{"repair": "git rm --quiet broken && git commit --quiet -m 'fix: mend the gate'"})
	err := r.Tend(t.Context(), "docs", Terminal{Out: &out, Err: io.Discard})
	statusErr := r.Status(t.Context(), &landed)
	docs := shell(t, repo, "git show main:docs.txt 2>&1 || true")
	if !claim.Holds(err == nil, docs == "the docs, brought up to date", statusErr == nil,
		!strings.Contains(landed.String(), "docs: stopped"), !strings.Contains(landed.String(), "docs: waiting")) {
		t.Errorf("kiln tend answered %v, and said\n%s\nmain's docs.txt holds %q, and kiln status said\n%s\nwant the "+
			"fix landed, neither stopped nor waiting", err, &out, docs, &landed)
	}
}
