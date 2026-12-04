package claude_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
)

// overage stands in for a claude that bills overage, then works on for 2 s to a result. It writes ran-on in its
// working directory once it has worked on. After the overage it runs no other program, so no child escapes a kill.
const overage = `#!/bin/bash
cat >/dev/null
mkfifo never && exec 3<>never
echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","isUsingOverage":true}}'
echo '{"type":"assistant","message":{"id":"m","content":[{"type":"text","text":"worked on"}]}}'
read -t 2 -u 3 _
echo '{"type":"result","is_error":false,"result":"Worked on at overage."}'
: >ran-on
`

// TestOverage holds that Run kills a session at its first event that bills overage. It reads none of the stream
// after, and answers a usage limit.
func TestOverage(t *testing.T) {
	const session = "0b8e6c1e-2f4d-4f6a-9b1c-3d5e7f9a1b2c"
	dir := t.TempDir()
	program := filepath.Join(dir, "claude")
	if err := os.WriteFile(program, []byte(overage), 0o700); err != nil {
		t.Fatal(err)
	}

	c := claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: filepath.Join(dir, "sessions")})
	ended, err := c.Run(t.Context(), claude.Launch{Session: session, Role: "build", Prompt: "Build x.", Dir: dir,
		Silence: time.Hour})
	stream, _ := os.ReadFile(filepath.Join(dir, "sessions", session, "stream.jsonl"))
	_, ranOn := os.Stat(filepath.Join(dir, "ran-on"))
	switch {
	case err != nil || ended.Limit == nil:
		t.Errorf("Run answered %+v, %v; want a usage limit", ended, err)
	case strings.Contains(string(stream), "worked on"):
		t.Errorf("Run read the stream past the overage:\n%s", stream)
	case !errors.Is(ranOn, fs.ErrNotExist):
		t.Errorf("the session worked on past the overage: %v", ranOn)
	}
}

// forking stands in for a claude that prints first, then forks children in a loop. A child that escapes the kill holds
// the session's output open for 20 s.
const forking = `#!/bin/bash
cat >/dev/null
echo '%s'
while :; do (sleep 20 &); done
`

// TestKillForks holds that Run returns promptly once it kills a session. It kills one at overage, when its context
// ends, or after its Silence. No child the session forked as it died holds Run past the kill. A child that did would
// hold Run for the whole grace that the package doc gives a child, 10 s. A run that kills every child takes a fraction
// of that, however loaded.
func TestKillForks(t *testing.T) {
	t.Parallel()
	const grace = 10 * time.Second
	cases := []struct {
		name, first        string
		silence            time.Duration
		interrupt, limited bool
		silent             bool
	}{
		{"overage", `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","isUsingOverage":true}}`, time.Hour,
			false, true, false},
		{"interrupted", `{"type":"system"}`, time.Hour, true, false, false},
		{"silent", `{"type":"system"}`, 300 * time.Millisecond, false, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for range 6 {
				began := time.Now()
				ended, err := runForking(t, c.first, c.silence, c.interrupt)
				_, silent := errors.AsType[*claude.Silent](err)
				switch took := time.Since(began); {
				case (ended.Limit != nil) != c.limited:
					t.Fatalf("Run answered %+v; want a usage limit: %v", ended, c.limited)
				case silent != c.silent:
					t.Fatalf("Run answered %v; want a *Silent: %v", err, c.silent)
				case took >= grace:
					t.Fatalf("Run took %v to return after the kill, so a child held the session's output", took)
				}
			}
		})
	}
}

// runForking runs forking, which prints first, through Run in a directory of its own, and answers how it ended.
// silence is the Launch's Silence. With interrupt, Run's context ends once the session has printed, and so forks as
// it dies.
func runForking(t *testing.T, first string, silence time.Duration, interrupt bool) (claude.Ended, error) {
	const session = "0b8e6c1e-2f4d-4f6a-9b1c-3d5e7f9a1b2d"
	dir := t.TempDir()
	program := filepath.Join(dir, "claude")
	if err := os.WriteFile(program, fmt.Appendf(nil, forking, first), 0o700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sessions := filepath.Join(dir, "sessions")
	if interrupt {
		go func() {
			defer cancel()
			for ctx.Err() == nil {
				info, err := os.Stat(filepath.Join(sessions, session, "stream.jsonl"))
				if err == nil && info.Size() > 0 {
					return
				}

				time.Sleep(10 * time.Millisecond)
			}
		}()
	}

	c := claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: sessions})
	return c.Run(ctx, claude.Launch{Session: session, Role: "build", Prompt: "Build x.", Dir: dir, Silence: silence})
}

// talking stands in for a claude that prints a line each 400 ms, 10 times, then its result. It talks for 4 s at least.
// Each sleep starts a process, so a few long sleeps outlast the Silence sooner than many short ones.
const talking = `#!/bin/bash
cat >/dev/null
for _ in $(seq 10); do echo '{"type":"system"}'; sleep 0.4; done
echo '{"type":"result","is_error":false,"result":"Talked."}'
`

// TestTalkingSession holds that Run measures a session's silence from its last line, not its start. A session that
// prints more often than its Silence runs to its result, however long it runs. Its Silence is 3 s, and no load
// stalls a shell nearly that long between two lines.
func TestTalkingSession(t *testing.T) {
	t.Parallel()
	const session = "0b8e6c1e-2f4d-4f6a-9b1c-3d5e7f9a1b2e"
	dir := t.TempDir()
	program := filepath.Join(dir, "claude")
	if err := os.WriteFile(program, []byte(talking), 0o700); err != nil {
		t.Fatal(err)
	}

	c := claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: filepath.Join(dir, "sessions")})
	l := claude.Launch{Session: session, Role: "build", Prompt: "Build x.", Dir: dir, Silence: 3 * time.Second}
	if ended, err := c.Run(t.Context(), l); err != nil || ended.Text != "Talked." {
		t.Errorf("Run answered %+v, %v; want the session's result", ended, err)
	}
}

// echoing stands in for a claude that answers how it ran: its first flag, then its prompt.
const echoing = `#!/bin/sh
printf '{"type":"result","is_error":false,"result":"%s %s"}\n' "$2" "$(cat)"
`

// TestBashTimeouts holds how long a session's command may run before Claude Code kills it. Run sets both limits, over
// any that kiln's environment holds.
func TestBashTimeouts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	program := filepath.Join(dir, "claude")
	script := "#!/bin/sh\ncat >/dev/null\n" + `printf '{"type":"result","is_error":false,"result":"%s %s"}\n' ` +
		`"$BASH_DEFAULT_TIMEOUT_MS" "$BASH_MAX_TIMEOUT_MS"` + "\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	env := append(os.Environ(), "BASH_DEFAULT_TIMEOUT_MS=1", "BASH_MAX_TIMEOUT_MS=2")
	c := claude.New(claude.Config{Program: program, Env: env, Sessions: filepath.Join(dir, "sessions")})
	l := claude.Launch{Session: claude.NewID(), Role: "build", Prompt: "Build x.", Dir: dir, Silence: time.Hour}
	if ended, err := c.Run(t.Context(), l); err != nil || ended.Text != "900000 1800000" {
		t.Errorf("Run answered %q, %v; want 15 and 30 minutes, in milliseconds", ended.Text, err)
	}
}

// TestBegun holds that Run starts a session with First while its stream holds no line. Run resumes it once the stream
// holds one. A kiln killed before a session's first line leaves a session Claude Code never held.
func TestBegun(t *testing.T) {
	t.Parallel()
	const session = "0b8e6c1e-2f4d-4f6a-9b1c-3d5e7f9a1b2f"
	dir := t.TempDir()
	program := filepath.Join(dir, "claude")
	if err := os.WriteFile(program, []byte(echoing), 0o700); err != nil {
		t.Fatal(err)
	}

	c := claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: filepath.Join(dir, "sessions")})
	l := claude.Launch{Session: session, Role: "build", Prompt: "Go on.", First: "Build x.", Dir: dir,
		Silence: time.Hour}
	for _, want := range []string{"--session-id Build x.", "--resume Go on."} {
		if ended, err := c.Run(t.Context(), l); err != nil || ended.Text != want {
			t.Errorf("Run answered %q, %v; want %q", ended.Text, err, want)
		}
	}
}
