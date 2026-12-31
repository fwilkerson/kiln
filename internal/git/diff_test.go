package git

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/fixture"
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

// TestNoSettingHidesAChange checks that kiln hears of each file that a commit changed, and gets all of the change,
// whatever git is set to hide. A zero byte in the text hides nothing either. A true binary does not fill the diff.
func TestNoSettingHidesAChange(t *testing.T) {
	t.Parallel()
	made := newRepo(t)

	run := func(t *testing.T, dir string, args ...string) string {
		t.Helper()

		out, err := git(t.Context(), dir, args...)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	// commit commits these files and a submodule, which is at the last commit so far.
	commit := func(files map[string]string) (lib, head string) {
		lib = run(t, made.Top, "rev-parse", "HEAD")
		for name, text := range files {
			put(t, made.Top, name, text)
			run(t, made.Top, "add", name)
		}

		run(t, made.Top, "update-index", "--add", "--cacheinfo", "160000,"+lib+",billing/lib")
		run(t, made.Top, "commit", "--quiet", "-m", "feat: tax")

		return lib, run(t, made.Top, "rev-parse", "HEAD")
	}

	_, from := commit(map[string]string{"billing/tax.go": "const Rate = 5\n"})
	lib, to := commit(map[string]string{"billing/tax.go": "const Rate = 7 // \x00\n", "billing/logo.png": "\x89PNG\x00"})

	info := func(t *testing.T, top, line string) { put(t, top, ".git/info/attributes", line+"\n") }
	for name, hide := range map[string]func(t *testing.T, top string){
		"the project's attributes": func(t *testing.T, top string) { put(t, top, ".gitattributes", "* -diff\n") },
		"the clone's attributes":   func(t *testing.T, top string) { info(t, top, "billing/* -diff") },
		"a driver that is binary": func(t *testing.T, top string) {
			info(t, top, "billing/* diff=quiet")
			run(t, top, "config", "diff.quiet.binary", "true")
		},
		"a limit on size": func(t *testing.T, top string) { run(t, top, "config", "core.bigFileThreshold", "1") },
		"a replaced object": func(t *testing.T, top string) {
			run(t, top, "replace", to+":billing/tax.go", from+":billing/tax.go")
		},
		"a submodule to ignore": func(t *testing.T, top string) {
			run(t, top, "config", "-f", ".gitmodules", "submodule.lib.path", "billing/lib")
			run(t, top, "config", "-f", ".gitmodules", "submodule.lib.ignore", "all")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			top := t.TempDir()
			fixture.CopyFS(t, top, os.DirFS(made.Top))

			hide(t, top)

			r, err := Find(t.Context(), top)
			if err != nil {
				t.Fatal(err)
			}

			names, err := r.Changed(t.Context(), from, to)
			if want := []string{"billing/lib", "billing/logo.png", "billing/tax.go"}; err != nil || !slices.Equal(names, want) {
				t.Errorf("git tells of a change in %q (%v), want %q", names, err, want)
			}

			files, err := r.Diff(t.Context(), from, to)
			if err != nil {
				t.Fatal(err)
			}

			diff := ""

			for _, f := range files {
				if diff += f.Hunks; f.Binary {
					diff += "a binary file"
				}
			}

			for _, want := range []string{"+Subproject commit " + lib, "const Rate = 7", "a binary file"} {
				if !strings.Contains(diff, want) {
					t.Errorf("the diff hides %q:\n%s", want, diff)
				}
			}

			if strings.Contains(diff, "PNG") {
				t.Errorf("the diff prints a binary file:\n%s", diff)
			}
		})
	}
}
