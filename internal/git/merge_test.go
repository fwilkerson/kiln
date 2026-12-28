package git

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRebaseKeepsTheCommits checks which commits come to stand on a newer main, who wrote them and who made them.
func TestRebaseKeepsTheCommits(t *testing.T) {
	t.Parallel()
	r := newRepo(t)

	run := func(args ...string) string {
		out, err := git(t.Context(), r.Top, args...)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	// add makes a commit of Session's on another one. It has a file hold its own name, or deletes the one that is there.
	add := func(parent, file string) string {
		run("checkout", "--quiet", "--detach", parent)

		if os.Remove(filepath.Join(r.Top, file)) != nil {
			put(t, r.Top, file, file)
		}

		run("add", "--all")
		run("-c", "user.name=Session", "commit", "--quiet", "-m", file)

		return run("rev-parse", "HEAD")
	}

	root := run("rev-parse", Main)
	first := add(root, "first")
	second := add(first, "second")
	moved := add(root, "other")
	landed := add(moved, "first")
	reverted := add(landed, "first")

	for _, c := range []struct{ name, base, from, to, without, want string }{
		{"work that stands there", root, root, second, "", "Session/Session first\nSession/Session second"},
		{"work on an older main", moved, root, second, "", "Session/Test first\nSession/Test second"},
		{"more than landed, which main reverted", reverted, first, second, first, "Session/Test second"},
		{"more than landed, which main dropped", root, first, second, first, "Session/Test second"},
		{"less than landed", landed, first, root, first, "Test/Test why"},
	} {
		head, conflicts, err := r.Rebase(t.Context(), c.base, c.from, c.to, c.without, "why")
		if err != nil || len(conflicts) > 0 {
			t.Errorf("%s: it conflicts in %q (%v)", c.name, conflicts, err)
			continue
		}

		if got := run("log", "--reverse", "--format=%an/%cn %s", c.base+".."+head); got != c.want {
			t.Errorf("%s: main gets\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}
