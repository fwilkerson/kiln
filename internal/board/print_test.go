package board

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/kiln"
)

// TestStatusListsSessionsThatAreNoJob checks that a session which the developer started is listed while it asks or
// works. It may do so in the main checkout or in any worktree. Nothing else in Rex is listed. A script stands in for
// rex.
func TestStatusListsSessionsThatAreNoJob(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	shop, tree, other := filepath.Join(dir, "shop"), filepath.Join(dir, "tree"), filepath.Join(dir, "other")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", shop},
		{"-C", shop, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "first"},
		{"-C", shop, "worktree", "add", "-q", tree},
		{"init", "-q", other},
	} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		// A commit hook runs the tests with GIT_DIR set, and git would then change the repository of the commit.
		cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args, err, out)
		}
	}

	const app = `"app":"claude-code"`
	tabs := []string{
		`{"block":"block:1","title":"Round a discount","dir":"` + shop + `","records":[{"state":"blocked",` +
			`"kind":"question","msg":"answer: Half up? (Yes · No)",` + app + `}]}`,
		`{"block":"block:2","title":"Claude Code","window":"window:0a10febea7","label":"Window 10febea7",` +
			`"session":"cart","dir":"` + tree + `","records":[{"state":"idle",` + app + `},` +
			`{"id":"a","state":"working","title":"Run the tests",` + app + `},{"id":"b","state":"working"}]}`,
		`{"block":"block:3","title":"Claude Code","label":"mine","dir":"` + tree + `","records":[` +
			`{"state":"working",` + app + `}]}`,
		`{"block":"block:4","title":"idle","dir":"` + shop + `","records":[{"state":"idle",` + app + `}]}`,
		`{"block":"block:5","title":"elsewhere","dir":"` + other + `","records":[{"state":"blocked",` + app + `}]}`,
		`{"block":"block:6","title":"no folder","records":[{"state":"blocked",` + app + `}]}`,
		`{"block":"block:7","title":"cargo","dir":"` + shop + `","records":[{"state":"working","app":"cargo"}]}`,
		`{"block":"block:8"}`,
	}
	script := "#!/bin/sh\n[ \"$1\" = do ] && cat <<'EOF'\n[" + strings.Join(tabs, ",") + "]\nEOF\n"
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	link := filepath.Join(dir, "link")
	if err := os.Symlink(shop, link); err != nil {
		t.Fatal(err)
	}

	repo, err := kiln.Open(t.Context(), link)
	if err != nil {
		t.Fatal(err)
	}

	now, err := repo.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	Print(&out, now)
	var got []string
	for l := range strings.Lines(out.String()) {
		if strings.HasPrefix(l, "tab ") {
			got = append(got, strings.TrimSpace(l))
		}
	}

	want := []string{
		"tab block:1: Round a discount, waits on you: Half up? (Yes · No)",
		"tab block:2: cart, at work: Run the tests",
		"tab block:3: mine, at work: at work",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("kiln status lists the tabs\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
