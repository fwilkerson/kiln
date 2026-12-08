package kiln

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/practices/claim"
)

// TestOnline holds what kiln reads as a connection to Claude's API. Any HTTP reply is one, whatever its status. So
// is a reply that comes after asks that got none, within onlineFor.
func TestOnline(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status int
		// unanswered counts the first requests the API closes with no reply.
		unanswered int32
	}{
		"a reply of 404":                  {status: http.StatusNotFound},
		"a reply of 500":                  {status: http.StatusInternalServerError},
		"a reply after two that got none": {status: http.StatusNotFound, unanswered: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var asked atomic.Int32
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if asked.Add(1) <= tc.unanswered {
					conn, _, _ := http.NewResponseController(w).Hijack()
					_ = conn.Close()
					return
				}

				w.WriteHeader(tc.status)
			}))

			t.Cleanup(api.Close)
			r := &Repo{env: []string{baseURLVar + "=" + api.URL + "/v1"}}
			online, host := r.online(t.Context())
			if !claim.Holds(online, host == api.Listener.Addr().String(), asked.Load() == tc.unanswered+1) {
				t.Errorf("online answered %v, asking %s %d times; want a connection, asked %d times", online, host,
					asked.Load(), tc.unanswered+1)
			}
		})
	}
}

// offlineURL is the URL of an API that answers no request, as with no connection.
func offlineURL() string {
	api := httptest.NewServer(http.NotFoundHandler())
	api.Close()
	return api.URL
}

// TestOnlyDueAgentsAsk holds that kiln asks for a connection only before the due run of a monitor with agent.md. A run
// by name, and a monitor with no agent.md, run the check with no connection.
func TestOnlyDueAgentsAsk(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		named Spec
		fixer map[string]string
	}{
		"a run by name":              {named: "m", fixer: map[string]string{monitorAgent: "Fix it.\n"}},
		"a monitor with no agent.md": {fixer: map[string]string{commandScript: "true\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
			shell(t, repo, "git init --quiet -b main && git config user.name t && git config user.email t@t")
			writeAll(t, repo, map[string]string{configFile: `{"gate": ["true"], "acceptanceTests": "a/{spec}/"}`})
			tc.fixer[checkScript] = "echo ran >>" + ran + "\n" + checkHealthy + "\n"
			writeMonitor(t, repo, "m", tc.fixer)
			shell(t, repo, "git add -A && git commit --quiet -m start")
			r, err := Open(t.Context(), repo, append(os.Environ(), baseURLVar+"="+offlineURL()))
			if err != nil {
				t.Fatal(err)
			}

			var out strings.Builder
			start := time.Now()
			err = r.MonitorRun(t.Context(), tc.named, &out)
			_, statErr := os.Stat(ran)
			if !claim.Holds(err == nil, statErr == nil, time.Since(start) < onlineFor) {
				t.Errorf("kiln monitor run answered %v after %s, and said:\n%s\nwant the check run, with no ask for a "+
					"connection", err, time.Since(start), &out)
			}
		})
	}
}

// TestSkipChangesNoStanding holds that a skipped monitor line is no run. After it, the monitor is as due, as held and
// as stuck as before it.
func TestSkipChangesNoStanding(t *testing.T) {
	ran := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	m := monitor{Name: "m", finder: checkScript, command: true, agent: true, Hours: defaultHours}
	line := func(found string) entry {
		return entry{Kind: monitorKind, Monitor: "m", At: ran, Main: "a", Entry: "e", Found: found, Build: "b"}
	}

	stuck := line(foundCouldNot)
	stuck.Past = true
	for name, lines := range map[string][]entry{
		"a fix that stopped": {line(foundFix), {Kind: outcomeKind, Build: "b", Outcome: outStopped}},
		"a stuck check":      {stuck},
		"a healthy run":      {line(foundHealthy)},
		"a fix whose session lost its connection": {line(foundFix),
			{Kind: outcomeKind, Build: "b", Outcome: outOffline}},
	} {
		t.Run(name, func(t *testing.T) {
			skip := entry{Kind: monitorKind, Monitor: "m", At: ran.Add(time.Hour), Main: "b", Found: foundSkipped}
			now, later := entry{Main: "a", Entry: "e"}, ran.Add(2*time.Hour)
			type standing struct {
				due, stuck bool
				held       string
			}
			standOf := func(h *history) standing {
				return standing{h.due(m, later), h.stuckAt(now), h.holds(m, now)}
			}

			before := standOf(histories(lines)["m"])
			after := standOf(histories(append(lines, skip, skip))["m"])
			if after != before {
				t.Errorf("after a skip, the monitor stands %+v; want %+v, as before it", after, before)
			}
		})
	}
}

// TestNotifiesAcrossLostConnections holds that a session that fails the same way twice notifies once. That holds with
// two fixes between, each ended with no connection.
func TestNotifiesAcrossLostConnections(t *testing.T) {
	var lines []entry
	for i, outcome := range []string{outFailed, outOffline, outOffline} {
		build := string(rune('a' + i))
		lines = append(lines, entry{Kind: monitorKind, Monitor: "m", Found: foundFix, Build: build},
			entry{Kind: outcomeKind, Build: build, Outcome: outcome})
	}

	if notifies(outFailed, histories(lines)["m"]) {
		t.Error("a session that failed as the monitor's last connected run did notifies; want nothing notified")
	}

	if !notifies(outFailed, histories(lines[2:])["m"]) {
		t.Error("a session that failed after fixes that only lost their connection notifies nothing; want a notice")
	}
}

// TestFailedFixRunResumes holds that a failed run of a fix's session runs once more, while Claude's API replies. The
// turn hears only the second run, which a failure ends as before. With no connection, or in a spec's build, the
// first failed run ends the turn.
func TestFailedFixRunResumes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fails         int
		fix, offline  bool
		runs          string
		heard         []bool
		lost, endsFix bool
	}{
		"a run that fails once":               {fails: 1, fix: true, runs: "first, failed", heard: []bool{false}},
		"a run that fails twice":              {fails: 2, fix: true, runs: "first, failed", heard: []bool{true}, endsFix: true},
		"a run that fails with no connection": {fails: 1, fix: true, offline: true, runs: "first", lost: true},
		"a spec's run that fails":             {fails: 1, runs: "first", heard: []bool{true}, endsFix: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _, _ := landingBuild(t)
			failsFirst(t, b, tc.fails)
			api := cmpOr(map[bool]string{true: offlineURL()}[tc.offline], os.Getenv(baseURLVar))
			b.r.env = append(b.r.env, baseURLVar+"="+api)
			if tc.fix {
				b.fix = &fixing{}
			}

			var heard []bool
			run := &turn{seat: codeSeat, heard: func(ended claude.Ended) answer {
				heard = append(heard, ended.Failed)
				return answer{over: ended.Failed}
			}}

			l := claude.Launch{Session: claude.NewID(), Prompt: "Fix it.", Dir: string(b.tree), Role: fixRole,
				Silence: time.Minute}
			_, err := b.talk(t.Context(), l, reason{Why: whyFirst}, run)
			_, lost := errors.AsType[*lostConnection](err)
			runs := startWhys(t, b)
			if !claim.Holds(lost == tc.lost, lost || err == nil, runs == tc.runs, slices.Equal(heard, tc.heard),
				run.over == tc.endsFix) {
				t.Errorf("talk answered %v after the runs %q, the turn heard failures %v, and over is %v; want the "+
					"runs %q, heard %v, over %v, and a lost connection %v", err, runs, heard, run.over, tc.runs,
					tc.heard, tc.endsFix, tc.lost)
			}
		})
	}
}

// failsFirst makes b's claude a program whose first fails runs end on an error, and whose later runs reply done.
func failsFirst(t *testing.T, b *build, fails int) {
	count := filepath.Join(t.TempDir(), "count")
	script := fmt.Sprintf(`#!/bin/sh
cat >/dev/null
echo run >>%s
if [ "$(grep -c run %s)" -le %d ]; then
  echo '{"type":"result","is_error":true,"result":"API Error: Connection error (ECONNRESET)"}'
else
  echo '{"type":"result","is_error":false,"result":"done"}'
fi
`, count, count, fails)
	program := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	b.r.claude = claude.New(claude.Config{Program: program, Sessions: filepath.Join(t.TempDir(), "sessions")})
}

// startWhys is why each run in b's ledger started, in order, joined with a comma and a space.
func startWhys(t *testing.T, b *build) string {
	entries, err := b.r.store.entries()
	if err != nil {
		t.Fatal(err)
	}

	var whys []string
	for _, e := range entries {
		if e.Kind == startKind {
			whys = append(whys, e.Why)
		}
	}

	return strings.Join(whys, ", ")
}

// TestLostConnection holds that a fix's session that fails with no connection answers lostConnection, with the
// session's error. The audit's run shows it, as each session of a fix runs through talk. A run with a connection, or
// a spec's build's, is read as any failed run.
func TestLostConnection(t *testing.T) {
	t.Parallel()
	const why = "API Error: Connection error (ENOTFOUND)"
	for name, tc := range map[string]struct {
		fix, online bool
		// want is the lost connection's why, or "" for a run read as any failed run.
		want string
	}{
		"a fix's audit with no connection":  {fix: true, want: why},
		"a fix's audit with a connection":   {fix: true, online: true},
		"a spec's audit with no connection": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _, main := landingBuild(t)
			replies(t, b, `{"type":"result","is_error":true,"result":"`+why+`"}`)
			api := cmpOr(map[bool]string{true: os.Getenv(baseURLVar)}[tc.online], offlineURL())
			b.r.env, b.auditing = append(b.r.env, baseURLVar+"="+api), main
			if tc.fix {
				b.fix = &fixing{}
			}

			l := claude.Launch{Session: claude.NewID(), Prompt: "Audit it.", Dir: string(b.tree), Role: auditRole,
				Silence: time.Minute}
			_, err := b.talk(t.Context(), l, reason{Why: whyAudit, Try: 1}, nil)
			var lost string
			if l, isLost := errors.AsType[*lostConnection](err); isLost {
				lost, err = l.why, nil
			}

			if !claim.Holds(lost == tc.want, err == nil) {
				t.Errorf("the audit's talk answered %v, as a lost connection %q; want one %q, or no error", err, lost,
					tc.want)
			}
		})
	}
}

// TestOfflineFixRunsNext holds a fix whose session fails once kiln has lost its connection. It notifies nothing, and
// names no kiln tend. kiln status says the monitor runs at the next kiln monitor run. That run, with a connection
// again, runs the check and a new fix.
func TestOfflineFixRunsNext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	off := filepath.Join(dir, "off")
	// The API replies until the fix's session writes off, then closes each request, as with no connection.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if exists(off) {
			conn, _, _ := http.NewResponseController(w).Hijack()
			_ = conn.Close()
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))

	t.Cleanup(api.Close)
	repo := t.TempDir()
	shell(t, repo, "git init --quiet -b main && git config user.name t && git config user.email t@t")
	writeAll(t, repo, map[string]string{agentFile(auditRole): "Read it.\n", configFile: `{"gate": ["true"], ` +
		`"acceptanceTests": "a/{spec}/", "notify": "printf '%s\\n' \"$KILN_NOTICE\" >>.git/notices"}`})
	writeMonitor(t, repo, "daily", map[string]string{monitorAgent: "Compare the docs with the code.\n",
		"monitor.json": `{"hours": 24, "recheck": false}`,
		checkScript:    "echo ran >>" + dir + "/checks\necho '{\"fix\": true, \"summary\": \"the docs drifted\"}'\n"})
	shell(t, repo, "git add -A && git commit --quiet -m start")
	r, err := Open(t.Context(), repo, append(os.Environ(), baseURLVar+"="+api.URL, nowVar+"=2026-11-14T10:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = removeTree(r.trees) })
	// The first fix's session takes the connection away, then fails. Each later session replies.
	script := "#!/bin/sh\ncat >/dev/null\necho call >>" + dir + "/calls\n" +
		"if [ \"$(grep -c call " + dir + "/calls)\" = 1 ]; then touch " + off + "\n" +
		`echo '{"type":"result","is_error":true,"result":"API Error: Connection error (ENOTFOUND)"}'; exit 1; fi` +
		"\n" + `echo '{"type":"result","is_error":false,"result":"The docs are true again."}'` + "\n"
	writeAll(t, dir, map[string]string{"claude": script})
	shell(t, dir, "chmod +x claude")
	r.claude = claude.New(claude.Config{Program: filepath.Join(dir, "claude"), Env: os.Environ(),
		Sessions: filepath.Join(dir, "sessions")})
	var ran, status strings.Builder
	_ = r.MonitorRun(t.Context(), "", &ran)
	statusErr := r.Status(t.Context(), &status)
	shown := status.String()
	if !claim.Holds(statusErr == nil, !exists(filepath.Join(repo, ".git", "notices")),
		regexp.MustCompile(`(?m)^daily: no connection, last ran .*, runs at the next kiln monitor run$`).
			MatchString(shown), !strings.Contains(shown, "kiln tend")) {
		t.Errorf("kiln monitor run said\n%s\nkiln status answered %v, and said\n%s\nwant no notice, and daily with "+
			"no connection, run at the next kiln monitor run, with no kiln tend", &ran, statusErr, shown)
	}

	// An hour later, kiln has a connection again.
	if err := os.Remove(off); err != nil {
		t.Fatal(err)
	}

	r.env = append(r.env, nowVar+"=2026-11-14T11:00:00Z")
	_ = r.MonitorRun(t.Context(), "", &ran)
	checks, calls := shell(t, dir, "grep -c ran checks"), shell(t, dir, "grep -c call calls")
	if checks != "2" || calls != "2" {
		t.Errorf("the check ran %s times, and claude %s times; want the check and a new fix run again, so 2 each. "+
			"kiln monitor run said\n%s", checks, calls, &ran)
	}
}
