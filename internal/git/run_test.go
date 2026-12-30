package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fwilkerson/kiln/internal/await"
)

// TestGitCutOffLeavesNoLock checks that git still works in a repository where kiln cut off another git.
func TestGitCutOffLeavesNoLock(t *testing.T) {
	t.Parallel()

	r := newRepo(t)
	hook := filepath.Join(r.Top, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}

	running := filepath.Join(t.TempDir(), "running")

	// The hook runs until the test deletes the file, and holds none of git's output.
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexec >/dev/null 2>&1\ntouch '"+running+
		"'\nwhile [ -e '"+running+"' ]; do sleep 0.01; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	put(t, r.Top, "page.go", "package changed\n")

	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)

	go func() {
		_, err := git(ctx, r.Top, "commit", "--all", "-m", "docs: change it")
		ended <- err
	}()

	await.Until(t, "the hook", func() bool { _, err := os.Stat(running); return err == nil })
	cancel()

	if err := <-ended; err == nil {
		t.Fatal("the commit was not cut off")
	}

	if err := os.Remove(running); err != nil {
		t.Fatal(err)
	}

	if _, err := git(t.Context(), r.Top, "add", "--all"); err != nil {
		t.Errorf("the next git fails: %v", err)
	}
}

// TestGitWaitsForALock checks that git goes on once another git lets go of a lock, and names a lock that stays.
func TestGitWaitsForALock(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	put(t, r.Top, "page.go", "package changed\n")
	put(t, r.Top, ".git/index.lock", "")

	// Time passes only while kiln waits here, and none while git runs.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()

		if _, err := git(ctx, r.Top, "add", "page.go"); err == nil || !strings.Contains(err.Error(), "index.lock") {
			t.Errorf("with a lock that stays, git gives %v, want the lock's name", err)
		}

		if ctx.Err() == nil {
			t.Error("git gave up on the lock at once")
		}

		time.AfterFunc(250*time.Millisecond, func() { _ = os.Remove(filepath.Join(r.Top, ".git", "index.lock")) })

		if _, err := git(t.Context(), r.Top, "add", "page.go"); err != nil {
			t.Errorf("with the lock gone, git gives %v", err)
		}
	})
}

// newRepo makes a repository with one file on main. git does no maintenance there, which a commit starts in the
// background, so a test can copy it.
func newRepo(t *testing.T) *Repo {
	t.Helper()
	top := t.TempDir()
	put(t, top, "page.go", "package shop\n")

	for _, args := range [][]string{{"init", "--quiet", "-b", "main"}, {"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"}, {"config", "commit.gpgsign", "false"}, {"config", "maintenance.auto", "false"}, {"add", "--all"},
		{"commit", "--quiet", "-m", "feat: add a page"}} {
		if _, err := git(t.Context(), top, args...); err != nil {
			t.Fatal(err)
		}
	}

	r, err := Find(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	return r
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
