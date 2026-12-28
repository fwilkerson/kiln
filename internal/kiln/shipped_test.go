package kiln

import (
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/monitor"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/plugin"
)

// TestBuilderAsksBeforePartialWorkLands checks that the session of a spec is told to ask the developer where it cannot
// build all of it. Its work would land otherwise, since kiln cannot tell.
func TestBuilderAsksBeforePartialWorkLands(t *testing.T) {
	t.Parallel()

	text, err := plugin.Files.ReadFile("agents/builder.md")
	if err != nil {
		t.Fatal(err)
	}

	if told := strings.Join(strings.Fields(string(text)), " "); !strings.Contains(told,
		"ask the developer with the AskUserQuestion tool before you end your turn") {
		t.Errorf("the builder is told %q", told)
	}
}

// TestFlakyGo checks that flaky-go names each test that failed, in the same words each time. A run that failed is never
// taken for a good one.
func TestFlakyGo(t *testing.T) {
	t.Parallel()
	flaky := shippedMonitor(t, "flaky-go")

	for _, c := range []struct {
		name, printed string
		status        string
		want          []string // none where the look is broken
	}{
		{"tests", "--- FAIL: TestSlow (0.27s)\n    --- FAIL: TestSlow/sub (0.00s)\n2--- FAIL: TestRace (0.01s)\n" +
			"FAIL\nFAIL\texample.com/a\t0.203s\nok  \texample.com/b\t0.1s\nFAIL\n", "1",
			[]string{"TestRace in example.com/a\nTestSlow in example.com/a"}},
		{"a test that exits", "FAIL in a log\n--- FAIL: TestA (0.27s)\nFAIL\nFAIL\texample.com/a\t0.203s\nexit status 1\n" +
			"FAIL\texample.com/b\t0.139s\nFAIL\n", "1", []string{"TestA in example.com/a\nexample.com/b"}},
		{"a build", "FAIL\texample.com/a [build failed]\nFAIL\n", "1", []string{"example.com/a [build failed]"}},
		{"go.mod", "go: errors parsing go.mod:\ngo.mod:1: unknown directive: modul\n", "1", nil},
		{"no go", "sh: go: command not found\n", "127", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			put(t, dir, "printed", c.printed)

			m := flaky

			m.Check = "go() { cat printed; return " + c.status + "; }; " + m.Check
			items, err := monitor.Check(t.Context(), m, dir, "")
			if !slices.Equal(items, c.want) || (err != nil) != (c.want == nil) {
				t.Errorf("the check finds %q (%v), want %q", items, err, c.want)
			}

			if c.want == nil && (err == nil || !strings.Contains(err.Error(), strings.TrimSpace(c.printed))) {
				t.Errorf("the look says %v, want what go printed", err)
			}
		})
	}
}

// TestShippedMonitorsAreReal checks that kiln can read each monitor that it ships. Otherwise a project hears of the fault
// only after kiln add.
func TestShippedMonitorsAreReal(t *testing.T) {
	t.Parallel()

	for _, name := range Shipped() {
		if m := shippedMonitor(t, name); !strings.Contains(m.Prompt, "{{found}}") {
			t.Errorf("the session of %s does not hear what the check found", name)
		}
	}
}

func shippedMonitor(t *testing.T, name string) settings.Monitor {
	t.Helper()

	text, err := shipped.ReadFile("monitors/" + name + ".md")
	if err != nil {
		t.Fatal(err)
	}

	r, _ := repoWithJob(t)
	commit(t, r.Top, map[string]string{settings.Monitors + "/" + name + ".md": string(text)})

	m, err := settings.ReadMonitor(t.Context(), r.git, name)
	if err != nil {
		t.Fatal(err)
	}

	return m
}
