package settings

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/git"
)

// TestSensitiveBehindASymlink checks that work waits where it changes what a sensitive name leads to, and that other
// work does not, also beside a symlink that leads out of the repository or to itself.
func TestSensitiveBehindASymlink(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		ask     string
		links   map[string]string
		changes string
		waits   bool
	}{
		"a folder that is one":             {"taxes/", map[string]string{"taxes": "rates"}, "rates/tax.go", true},
		"a file behind one":                {"taxes/tax.go", map[string]string{"taxes": "rates"}, "rates/tax.go", true},
		"another file behind it":           {"taxes/tax.go", map[string]string{"taxes": "rates"}, "rates/cart.go", false},
		"one in another case":              {"Taxes/", map[string]string{"taxes": "Rates"}, "rates/tax.go", true},
		"one in another Unicode form":      {"a/", map[string]string{"a": "cafe\xcc\x81"}, "caf\xc3\xa9/tax.go", true},
		"one in .claude":                   {"", map[string]string{".claude/skills/ours": "../../skills/ours"}, "skills/ours/SKILL.md", true},
		"one in .kiln":                     {"", map[string]string{".kiln/monitors/todos.md": "../../todos.md"}, "todos.md", true},
		"one behind another":               {"a/", map[string]string{"a": "b", "b": "rates"}, "rates/tax.go", true},
		"one in a folder behind one":       {"a/", map[string]string{"a": "b", "b/c": "../rates"}, "rates/tax.go", true},
		"one with .. behind another":       {"a/", map[string]string{"a": "deep/../tax.go", "deep": "rates/eu"}, "rates/tax.go", true},
		"one on the way":                   {"a/tax.go", map[string]string{"a": "rates"}, "a", true},
		"one out and back in":              {"a/", map[string]string{"a": "../shop/rates"}, "rates/tax.go", true},
		"one back in by another path":      {"a/", map[string]string{"a": "../alias/shop/rates", "../alias": "."}, "rates/tax.go", true},
		"one in .claude by another path":   {"", map[string]string{".claude/skills/ours": "../../../alias/shop/skills/ours", "../alias": "."}, "skills/ours/SKILL.md", true},
		"one behind one that git ignores":  {"a/", map[string]string{"a": "node_modules/tax", "node_modules/tax": "../rates"}, "rates/tax.go", true},
		"one that git ignores":             {"web/", map[string]string{"web/node_modules/tax": "../../rates"}, "rates/tax.go", true},
		"one that leads out":               {"a/", map[string]string{"a": "../../rates", ".claude/b": "/rates"}, "rates/tax.go", false},
		"one to what holds the repository": {"a/", map[string]string{"a": "../..", "b": "rates"}, "rates/tax.go", false},
		"one that leads to itself":         {"a/x", map[string]string{"a": "a/b", ".claude/b": "c", ".claude/c": "b"}, "rates/tax.go", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			repo := linked(t, filepath.Join(t.TempDir(), "shop"), c.links)

			var ask []string
			if c.ask != "" {
				ask = []string{c.ask}
			}

			names, err := Config{Ask: ask}.Sensitive(t.Context(), repo, "main")
			touches := func(name string) bool { return Under(c.changes, name) || Under(name, c.changes) }

			if err != nil || slices.ContainsFunc(names, touches) != c.waits {
				t.Errorf("work waits where it changes %q (%v). Want that it waits with a change of %s: %t",
					names, err, c.changes, c.waits)
			}
		})
	}
}

// TestSensitiveByAnyPathOfTheDisk checks that work waits behind a symlink that names the repository in a way which the
// disk takes for the same, such as one in another case on a Mac.
func TestSensitiveByAnyPathOfTheDisk(t *testing.T) {
	t.Parallel()

	for name, path := range map[string]func(string) string{
		"another case": strings.ToUpper,
		"a firmlink":   func(top string) string { return "/System/Volumes/Data" + top },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}

			top := filepath.Join(dir, "shop")
			repo := linked(t, top, map[string]string{"a": filepath.Join(path(top), "rates")})

			if _, err := os.Stat(path(top)); err != nil {
				t.Skip("this disk has no such path")
			}

			names, err := Config{Ask: []string{"a/"}}.Sensitive(t.Context(), repo, "main")
			if err != nil || !slices.Contains(names, "rates") {
				t.Errorf("work waits where it changes %q (%v), want what the symlink leads to", names, err)
			}
		})
	}
}

// TestSensitiveGoesByTheCommit checks that work waits behind the symlinks of main, also while the developer has another
// branch checked out, with a symlink where main has a folder.
func TestSensitiveGoesByTheCommit(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		ask     string
		links   map[string]string // on main
		other   string            // where Taxes leads on the other branch
		changes string
	}{
		"a symlink in the folder":   {"a/", map[string]string{"a": "Taxes/eu", "Taxes/eu": "../eu"}, "rates", "eu/tax.go"},
		"one below a sensitive one": {"taxes/", map[string]string{"Taxes/eu": "../eu"}, "rates", "eu/tax.go"},
		"a symlink to the top":      {"Taxes/tax.go", map[string]string{"Taxes/eu": "../eu"}, ".", "Taxes/tax.go"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			top := filepath.Join(t.TempDir(), "shop")
			repo := linked(t, top, c.links)

			gitIn(t, top, "", "switch", "--quiet", "-c", "other")

			taxes := filepath.Join(top, "Taxes")
			if err := errors.Join(os.RemoveAll(taxes), os.Symlink(c.other, taxes)); err != nil {
				t.Fatal(err)
			}

			commitAll(t, top)

			names, err := Config{Ask: []string{c.ask}}.Sensitive(t.Context(), repo, "main")
			if err != nil || !slices.ContainsFunc(names, func(name string) bool { return Under(c.changes, name) }) {
				t.Errorf("work waits where it changes %q (%v), want that it waits with a change of %s", names, err, c.changes)
			}
		})
	}
}

// TestSensitiveInAnySpelling checks that no file gets past the developer by the spelling of its name. A Mac's disk takes
// .Claude/ for .claude/, and é for e with a combining accent.
func TestSensitiveInAnySpelling(t *testing.T) {
	t.Parallel()

	for file, name := range map[string]string{
		".Claude/settings.json":    ".claude",
		"billing/tax.go":           "Billing/",
		"caf\xc3\xa9/tax.go":       "cafe\xcc\x81/", // both are shown as café
		"CAF\xc3\x89/tax.go":       "cafe\xcc\x81/",
		"\xc5\xbfrc/tax.go":        "src/", // a long s
		"stra\xc3\x9fe/tax.go":     "STRASSE/",
		"\xe1\x8e\xa0/tax.go":      "\xea\xad\xb0/",      // one Cherokee letter in both cases
		"a\xcd\x85\xcc\x81/tax.go": "a\xcc\x81\xce\xb9/", // two accents, one of which has a letter as its other case
	} {
		if !Under(file, name) {
			t.Errorf("%+q is not under %+q", file, name)
		}
	}

	for file, name := range map[string]string{"cafe/tax.go": "caf\xc3\xa9/", "billings/tax.go": "billing/"} {
		if Under(file, name) {
			t.Errorf("%+q is under %+q", file, name)
		}
	}
}

// TestSymlinksInTwoSpellingsBothLead checks that work waits behind each of two symlinks whose names a Mac's disk takes
// for the same. git holds both, such as where they were committed on Linux.
func TestSymlinksInTwoSpellingsBothLead(t *testing.T) {
	t.Parallel()

	top := t.TempDir()
	gitIn(t, top, "", "init", "--quiet", "-b", "main")
	gitIn(t, top, "commit refs/heads/main\ncommitter Test <test@example.com> 0 +0000\ndata 0\n"+
		"M 120000 inline stra\xc3\x9fe\ndata 5\nrates\nM 120000 inline strasse\ndata 7\nbilling\n",
		"fast-import", "--quiet")

	repo, err := git.Find(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	names, err := Config{Ask: []string{"strasse/tax.go"}}.Sensitive(t.Context(), repo, "main")
	if err != nil || !slices.Contains(names, "rates/tax.go") || !slices.Contains(names, "billing/tax.go") {
		t.Errorf("work waits where it changes %q (%v), want what both symlinks lead to", names, err)
	}
}

// commitAll commits all that a folder holds.
func commitAll(t *testing.T, top string) {
	t.Helper()
	gitIn(t, top, "", "add", "--all")
	gitIn(t, top, "", "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", "chore: link")
}

// gitIn runs git in a folder.
func gitIn(t *testing.T, dir, stdin string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(stdin)
	// A commit hook runs the tests with GIT_DIR set, and git would then change the repository of the commit.
	cmd.Env = git.OutsideHook(os.Environ())

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", args, err, out)
	}
}

// linked makes a repository in top whose main holds a few files, and these symlinks. git ignores those below
// node_modules.
func linked(t *testing.T, top string, links map[string]string) *git.Repo {
	t.Helper()

	files := map[string]string{".gitignore": "node_modules\n", "todos.md": "Do them.\n"}
	for _, dir := range []string{"eu", "rates", "rates/eu"} {
		files[dir+"/tax.go"] = "5\n"
	}

	for name, text := range files {
		file := filepath.Join(top, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}

	for link, to := range links {
		link = filepath.Join(top, link)
		if err := errors.Join(os.MkdirAll(filepath.Dir(link), 0o755), os.Symlink(to, link)); err != nil {
			t.Fatal(err)
		}
	}

	gitIn(t, top, "", "init", "--quiet", "-b", "main")
	commitAll(t, top)

	repo, err := git.Find(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	return repo
}
