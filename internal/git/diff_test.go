package git

import (
	"slices"
	"strings"
	"testing"
)

// TestDiffOfLeavesOutTheRest checks what some commits changed where others are among them: on main between two landings,
// on the very lines that changed, or merged into a branch.
func TestDiffOfLeavesOutTheRest(t *testing.T) {
	t.Parallel()
	r := newRepo(t)

	run := func(args ...string) string {
		out, err := git(t.Context(), r.Top, args...)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	// add makes a commit on another one, in which a file holds some text.
	add := func(parent, file, text string) string {
		run("checkout", "--quiet", "--detach", parent)
		put(t, r.Top, file, text)
		run("add", "--all")
		run("commit", "--quiet", "-m", file)

		return run("rev-parse", "HEAD")
	}

	first := add(run("rev-parse", Main), "its.txt", "one\n")
	other := add(first, "other.txt", "other\n")
	same := add(other, "its.txt", "one\nother\n")

	run("checkout", "--quiet", "--detach", first)
	run("merge", "--quiet", "--no-ff", "-m", "merge", other)
	merge := run("rev-parse", "HEAD")

	for name, c := range map[string]struct {
		commits []string
		want    string
	}{
		"another file between":     {[]string{first, add(other, "its.txt", "two\n")}, "its.txt +two"},
		"the same lines between":   {[]string{first, add(same, "its.txt", "one\nits\n")}, "its.txt +one, its.txt -other +its"},
		"a merge of what is there": {[]string{first, merge, add(merge, "new.txt", "new\n")}, "its.txt +one, new.txt +new"},
	} {
		files, err := r.DiffOf(t.Context(), c.commits)
		if err != nil {
			t.Fatal(err)
		}

		var got []string

		for _, f := range files {
			changed := slices.DeleteFunc(strings.Split(f.Hunks, "\n"), func(l string) bool { return !strings.ContainsAny(l[:1], "+-") })
			got = append(got, f.Name+" "+strings.Join(changed, " "))
		}

		if text := strings.Join(got, ", "); text != c.want {
			t.Errorf("%s: the diff holds %q, want %q", name, text, c.want)
		}
	}
}
