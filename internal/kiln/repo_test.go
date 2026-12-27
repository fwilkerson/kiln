package kiln

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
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

// TestScriptFailsInsideAPipe checks that a gate or a check fails with any command of a pipe. It goes on where the next
// command had read enough, and so cut one off.
func TestScriptFailsInsideAPipe(t *testing.T) {
	t.Parallel()
	const forever = "while :; do echo a; done" // the shell itself is cut off here, and no program
	const trap = "{ trap 'echo b >&2' EXIT; yes a; }"
	for _, c := range []struct {
		command, prints string
		fails           bool
	}{
		{"no-such-tool | sort", "", true},
		{"no-such-tool | yes | head -1", "", true},
		{"(exit 3) | sort | cat", "", true},
		{"echo a | (exit 3) | sort", "", true},
		{"{ set -e; false; echo a; } | cat", "", true},
		{"found=$(no-such-tool | sort) || exit 1", "", true},
		{"cat <<end | (exit 3) | sort\na\nend", "", true},
		{"echo 'a", "", true},
		{"(exit 3); { s=$?; echo a; exit $s; } | cat", "", true},
		{"! echo a | grep -q a", "", true},
		{"(exit 3) | sort || true; echo b", "b\n", false},
		{"! (exit 3) | sort", "", false},
		{"! echo a | grep -q b", "", false},
		{"! echo a | cat | grep -q b", "", false},
		{"time echo a | cat", "a\n", false},
		{"set -e; if (exit 3); then :; else echo $? | cat; fi", "3\n", false},
		{trap + " | head -1", "a\n", false},
		{"yes a | head -1", "a\n", false},
		{"yes a | cat | head -1", "a\n", false},
		{forever + " | head -1", "a\n", false},
		{"{ yes a | cat; } | head -1", "a\n", false},
		{"yes a | grep -q a && echo b", "b\n", false},
		{"if yes a | grep -q a; then echo b; fi", "b\n", false},
		{"set -e; a=$(yes a | head -1); echo \"$a`yes b | head -1`\"", "ab\n", false},
	} {
		t.Run(c.command, func(t *testing.T) {
			t.Parallel()
			var out, failed bytes.Buffer
			err := script(t.Context(), t.TempDir(), c.command, &out, &failed)
			if (err != nil) != c.fails {
				t.Errorf("it gives %v, want an error: %t\n%s", err, c.fails, failed.String())
			}

			if !c.fails && out.String() != c.prints {
				t.Errorf("it prints %q, want %q", out.String(), c.prints)
			}
		})
	}
}
