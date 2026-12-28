package kiln

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGitCutOffLeavesNoLock checks that git still works in a repository where kiln cut off another git.
func TestGitCutOffLeavesNoLock(t *testing.T) {
	t.Parallel()

	r, _ := repoWithJob(t)
	hook := filepath.Join(r.Top, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	wait, _ := during(t, func() error { cancel(); return nil })
	// The hook ends by itself, and holds none of git's output.
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexec >/dev/null 2>&1\n"+wait+"sleep 0.2\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	put(t, r.Top, "bugs/gone.md", "# Changed\n")

	if _, err := git(ctx, r.Top, "commit", "--all", "-m", "docs: change it"); err == nil {
		t.Fatal("the commit was not cut off")
	}

	if _, err := git(t.Context(), r.Top, "add", "--all"); err != nil {
		t.Errorf("the next git fails: %v", err)
	}
}

// TestGitWaitsForALock checks that git goes on once another git lets go of a lock, and names a lock that stays.
func TestGitWaitsForALock(t *testing.T) {
	t.Parallel()
	r, _ := repoWithJob(t)
	put(t, r.Top, "page.go", "package shop\n")
	put(t, r.Top, ".git/index.lock", "")

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()

	if _, err := git(ctx, r.Top, "add", "page.go"); err == nil || !strings.Contains(err.Error(), "index.lock") {
		t.Errorf("with a lock that stays, git gives %v, want the lock's name", err)
	}

	if ctx.Err() == nil {
		t.Error("git gave up on the lock at once")
	}

	time.AfterFunc(200*time.Millisecond, func() { _ = os.Remove(filepath.Join(r.Top, ".git", "index.lock")) })

	if _, err := git(t.Context(), r.Top, "add", "page.go"); err != nil {
		t.Errorf("with the lock gone, git gives %v", err)
	}
}

// TestScript checks that a gate or a check runs as it is written, and fails with any command of a pipe. Where the next
// command only cut one off, the error says so, and what to write instead.
func TestScript(t *testing.T) {
	t.Parallel()

	const cut = "exit status 141: a command in a pipe was cut off, since the next one had read enough. " +
		"If that is no failure, have the next one read all, as sed -n 1p does for head -1, and grep for grep -q"
	for _, c := range []struct{ command, prints, fails string }{
		{"((echo a); echo b)", "a\nb\n", ""},
		{"echo 'echo a | (exit 3) | cat' >part; . ./part", "", "exit status 3"},
		{"no-such-tool 2>/dev/null | cat", "", "exit status 127"},
		{"yes a | head -1", "a\n", cut},
		{"echo 'yes a | head -1' >part; . ./part", "a\n", cut},
		{"seq 1 200000 | sed -n 1p", "1\n", ""},
	} {
		t.Run(c.command, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer

			fails := ""
			if err := script(t.Context(), t.TempDir(), c.command, &out, &out); err != nil {
				fails = err.Error()
			}

			if out.String() != c.prints || fails != c.fails {
				t.Errorf("it prints %q and fails with %q, want %q and %q", out.String(), fails, c.prints, c.fails)
			}
		})
	}
}
