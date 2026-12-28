package kiln

import (
	"context"
	"runtime"
	"slices"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/launchd/launchdtest"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestChoicesAreWhatACommandTakes checks that the names offered for a command are those it would take now, and no
// others.
func TestChoicesAreWhatACommandTakes(t *testing.T) {
	r, works := shop(t, settings.Config{Gate: []string{"true"}}, "")
	spec := func(name string) string { return settings.Specs + "/" + name + ".md" }
	commit(t, r.Top, map[string]string{
		spec("gone"): "# Gone\n", spec("deaf"): "# Deaf\n", spec("built"): "# Built\n", spec("changed"): "# Changed\n", spec("edited"): "# Edited\n", spec("free"): "# Free\n",
		settings.Monitors + "/lint.md": "---\ncheck: true\n---\nFix it.\n",
	})

	read, err := r.git.Versions(t.Context(), "main", settings.Specs)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"changed", "deaf", "gone"} {
		read[spec(name)] = "100644 blob before"
	}

	err = r.book.Update(t.Context(), func(b *book.Book) error {
		for _, is := range []job.Facts{
			{ID: "built", Spec: true, State: job.Working, Block: "block:asks"},
			{ID: "changed", Spec: true, State: job.Working},
			{ID: "edited", Spec: true, State: job.Ready},
			{ID: "deaf", Spec: true, State: job.Working, Block: "block:permits"},
			{ID: "gone", Spec: true, State: job.Dropped},
			{ID: "over", State: job.Landed},
		} {
			is.Read = read
			b.Add(jobtest.New(t, is))
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	put(t, r.Top, spec("edited"), "# Edited since\n")
	put(t, r.Top, spec("new"), "# New\n")
	put(t, r.Top, spec("no name"), "# A name that no job can have\n")

	tab := func(block, state, kind string) string {
		return `{"block":"block:` + block + `","dir":"` + r.Top + `","title":"Mine","records":[{"app":"` + claude.App +
			`","state":"` + state + `","kind":"` + kind + `"}]}`
	}
	rextest.Fake(t, "[ $1 != all ] || echo '["+tab("asks", "blocked", "question")+","+
		tab("permits", "blocked", "permission")+","+tab("own", "working", "")+"]'")

	check := func(command string, names func(context.Context) ([]Choice, error), want ...string) {
		t.Helper()

		can, err := names(t.Context())
		if err != nil {
			t.Errorf("%s: %v", command, err)
		}

		var got []string
		for _, c := range can {
			got = append(got, c.Name)
		}

		slices.Sort(got)

		if !slices.Equal(got, want) {
			t.Errorf("kiln %s is offered %q, want %q", command, got, want)
		}
	}

	check("build", r.CanBuild, "changed", "edited", "free", "new")
	check("accept", r.CanAccept, "edited")
	check("drop", r.CanDrop, works, "built", "changed", "deaf", "edited", "over")
	check("wait", r.CanWait, works, "built", "changed", "deaf", "edited")
	check("say", r.CanSay, "block:own", works, "built", "changed", "edited", "over")
	check("run", r.CanRun, "bugs", "lint")
	check("add", r.CanAdd, "architecture", "deps-go", "flaky-go", "hunt")

	mustGit(t, r.Top, "checkout", "--quiet", "-b", "other")
	check("build on another branch", r.CanBuild, "changed", "free")
	put(t, r.Top, spec("free"), "# Free since\n") // which kiln build cannot commit there
	check("build of what only another branch has", r.CanBuild, "changed")

	if runtime.GOOS != "darwin" {
		return // only macOS has launchd
	}

	launchdtest.Fake(t)

	if err := r.On(t.Context(), "lint"); err != nil {
		t.Fatal(err)
	}

	check("on", r.CanTurnOn, "bugs")
	check("off", r.CanTurnOff, "lint")
}
