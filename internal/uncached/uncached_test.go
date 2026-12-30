package uncached

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/git"
)

// TestFindLeavesOutQuickTests checks that a package is found only where its tests take a second or more.
func TestFindLeavesOutQuickTests(t *testing.T) {
	t.Parallel()

	again, err := Find(t.Context(), project(t, map[string]string{"a.txt": "a"}),
		"printf 'ok  \\texample.com/slow\\t1.0s\\nok  \\texample.com/quick\\t0.9s\\n'")
	if want := []string{"example.com/slow"}; err != nil || !slices.Equal(again, want) {
		t.Errorf("it finds %q (%v), want %q", again, err, want)
	}
}

// TestFindNamesWhatGoRunsAgain checks with the real go that only a package whose tests are tied to one checkout is
// found.
func TestFindNamesWhatGoRunsAgain(t *testing.T) {
	t.Parallel()

	test := func(does string) string {
		return "package shop\n\nimport (\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc Test(t *testing.T) {\n" + does +
			"\n\tif _, err := os.Stat(t.TempDir()); err != nil {\n\t\tt.Fatal(err)\n\t}\n\t_ = time.Second\n}\n"
	}
	top := project(t, map[string]string{
		"go.mod":            "module example.com/shop\n\ngo 1.27\n",
		"healthy/a_test.go": test("time.Sleep(time.Second)"),
		"moves/a_test.go":   test("time.Sleep(time.Second); t.Chdir(t.TempDir())"),
		"opens/a_test.go":   test("time.Sleep(time.Second); os.ReadFile(\"../go.mod\")"),
		"none/none.go":      "package none\n",
	})

	again, err := Find(t.Context(), filepath.Join(top, "none"), "")
	if want := []string{"example.com/shop/moves", "example.com/shop/opens"}; err != nil || !slices.Equal(again, want) {
		t.Errorf("it finds %q (%v), want %q", again, err, want)
	}
}

// TestFindTrustsNoFailedRun checks that a run that tells nothing is an error with what it printed, never good news, and
// that its clones are gone.
func TestFindTrustsNoFailedRun(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, command string }{
		{"a test fails", "printf 'ok  \\texample.com/a\\t2.1s\\nFAIL\\texample.com/b\\t0.2s\\n'; exit 1"},
		{"no line for a package", "echo FAIL or not, who knows"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			top, seen := project(t, map[string]string{"a.txt": "a"}), filepath.Join(t.TempDir(), "seen")

			again, err := Find(t.Context(), top, "pwd >>'"+seen+"'; "+c.command)
			if len(again) > 0 || err == nil || !strings.Contains(err.Error(), "FAIL") {
				t.Errorf("it finds %q (%v), want an error with what the command printed", again, err)
			}

			clone, err := os.ReadFile(seen)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := os.Stat(strings.TrimSpace(string(clone))); !os.IsNotExist(err) {
				t.Errorf("the clone %s is still there (%v)", clone, err)
			}
		})
	}
}

// project makes a repository with one commit, which holds files.
func project(t *testing.T, files map[string]string) (top string) {
	t.Helper()
	top = t.TempDir()

	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(top, name)), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(top, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.CommandContext(t.Context(), "sh", "-ec", "git init --quiet -b main; git add --all; "+
		"git -c user.name=Test -c user.email=test@example.com -c commit.gpgsign=false commit --quiet -m 'feat: sell'")
	cmd.Dir, cmd.Env = top, git.OutsideHook(os.Environ())

	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, said)
	}

	return top
}
