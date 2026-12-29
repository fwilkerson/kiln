package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoneSince checks that a file which came back after a commit deleted it no longer counts as gone since that one,
// however it came back and went again. Else work lands for a report that the developer withdrew.
func TestGoneSince(t *testing.T) {
	t.Parallel()

	withdraw := []string{"rm --quiet page.go", "commit --quiet -m withdraw"}

	for name, c := range map[string]struct {
		then []string // what the developer has git do on main after the deletion, which the branch gone names
		want bool
	}{
		"it goes again in a merge": {append([]string{
			"checkout --quiet -b theirs", "commit --quiet --allow-empty -m beside", "checkout --quiet main",
			"revert --no-edit gone", "merge --quiet --no-ff --no-commit theirs",
		}, withdraw...), false},
		"a merge kept it": {append([]string{
			"checkout --quiet -b theirs gone^", "merge --quiet --no-commit --no-ff main",
			"checkout --quiet gone^ -- page.go", "commit --quiet -m keep", "checkout --quiet main",
			"merge --quiet --ff-only theirs",
		}, withdraw...), false},
		"a copy of the commit deletes it again": {[]string{"revert --no-edit gone", "cherry-pick gone"}, false},
		"the same, and main was rebased": {[]string{
			"revert --no-edit gone", "cherry-pick gone", "checkout --quiet -b theirs gone^",
			"commit --quiet --allow-empty -m beside", "checkout --quiet main", "rebase --quiet theirs",
		}, false},
		"a move brought it back, and the developer has git follow those": {append([]string{
			"config log.follow true", "revert --no-edit gone", "mv page.go other.go", "commit --quiet -m move",
			"branch --force gone", "mv other.go page.go", "commit --quiet -m back",
		}, withdraw...), false},
		"a branch from before it was merged, which had it go and come back": {[]string{
			"checkout --quiet -b theirs gone^", "rm --quiet page.go", "commit --quiet -m move", "revert --no-edit HEAD",
			"merge --quiet --no-edit main", "checkout --quiet main", "merge --quiet --ff-only theirs",
		}, true},
		"what main was rebased on lacked it already": {append(append([]string{
			"checkout --quiet -b theirs gone^"}, withdraw...),
			"checkout --quiet main", "rebase --quiet --reapply-cherry-picks --empty=keep theirs",
		), false},
		"the commit is itself such a copy": {[]string{
			"revert --no-edit gone", "cherry-pick gone", "branch --force gone",
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)

			for _, args := range append([]string{"rm --quiet page.go", "commit --quiet -m fix", "branch gone"}, c.then...) {
				if _, err := git(t.Context(), r.Top, strings.Fields(args)...); err != nil {
					t.Fatal(err)
				}
			}

			if version, err := r.Version(t.Context(), Main, "page.go"); err != nil || version != "" {
				t.Fatalf("main holds the file as %q (%v)", version, err)
			}

			if gone, err := r.GoneSince(t.Context(), "gone", Main, "page.go"); err != nil || gone != c.want {
				t.Errorf("the file is gone since: %t (%v), want %t", gone, err, c.want)
			}
		})
	}
}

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
