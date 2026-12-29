package landing

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/landing/landingtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestMoreWorkLandsOnceKilnDeletedASpecThatAMergeKept checks that kiln's own deletion of a spec counts, also where the
// session had deleted it before and the developer kept it as they merged.
func TestMoreWorkLandsOnceKilnDeletedASpecThatAMergeKept(t *testing.T) {
	t.Parallel()
	w, id := build(t)
	commit(t, w.git.Top, map[string]string{"hello.md": "Hello\n"}) // so that what passes is not the session's own commit
	commit(t, w.worktree(id).Dir, map[string]string{"billing/cart.go": "package shop\n", theSpec: ""})

	if _, j := finish(t, w, id, false); j.State != job.Ready {
		t.Fatalf("the build is %s: %s", j.State, j.Note)
	}

	mustGit(t, w.git.Top, "merge", "--quiet", "--no-ff", "--no-commit", "kiln/"+id)
	mustGit(t, w.git.Top, "checkout", "HEAD", "--", theSpec)
	mustGit(t, w.git.Top, "commit", "--quiet", "-m", "feat: merge the build")

	if _, j := finish(t, w, id, true); j.State != job.Landed || holds(t, w, theSpec, "") {
		t.Fatalf("the build is %s, want that it landed and its spec is gone: %s", j.State, j.Note)
	}

	asksForMore(t, w, id)
	commit(t, w.worktree(id).Dir, map[string]string{"sort.go": "package shop\n"})

	if _, j := finish(t, w, id, false); !holds(t, w, "sort.go", "") {
		t.Errorf("what the session added did not land: %s", j.Note)
	}
}

// TestMoreWorkLandsOnceTheReportWentWithTheJob checks that what a session adds lands by itself where kiln or the job's
// own work deleted the report, whatever the developer did to the history of main since.
func TestMoreWorkLandsOnceTheReportWentWithTheJob(t *testing.T) {
	t.Parallel()

	fixes := func(t *testing.T, w *Way, id, file string, want job.State) {
		t.Helper()
		commit(t, w.worktree(id).Dir, map[string]string{file: "package shop\n", theBug: ""})

		if tell, j := finish(t, w, id, false); j.State != want {
			t.Fatalf("the fix is %s (%s), and its session is told %q", j.State, j.Note, tell)
		}
	}

	for name, went := range map[string]func(t *testing.T, w *Way, id string){
		"by kiln done": func(t *testing.T, w *Way, id string) {
			if tell, err := w.NothingToLand(t.Context(), id, "it works as meant"); err != nil || tell != "" {
				t.Fatalf("the session is told %q (%v)", tell, err)
			}
		},
		"by kiln done, and git forgot that commit once main was rebased": func(t *testing.T, w *Way, id string) {
			mustGit(t, w.git.Top, "branch", "theirs")

			if tell, err := w.NothingToLand(t.Context(), id, "it works as meant"); err != nil || tell != "" {
				t.Fatalf("the session is told %q (%v)", tell, err)
			}

			mustGit(t, w.git.Top, "checkout", "--quiet", "theirs")
			commit(t, w.git.Top, map[string]string{"hello.md": "Hello\n"})
			mustGit(t, w.git.Top, "checkout", "--quiet", "main")
			mustGit(t, w.git.Top, "rebase", "--quiet", "theirs")
			mustGit(t, w.worktree(gateID).Dir, "checkout", "--quiet", "--detach", "main") // as the next gate does
			mustGit(t, w.git.Top, "update-ref", "-d", "ORIG_HEAD")
			mustGit(t, w.git.Top, "reflog", "expire", "--expire=now", "--all")
			mustGit(t, w.git.Top, "gc", "--quiet", "--prune=now")
		},
		"and main was rebased": func(t *testing.T, w *Way, id string) {
			mustGit(t, w.git.Top, "branch", "theirs")
			fixes(t, w, id, "page.go", job.Landed)

			fix, err := w.git.MainTip(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			mustGit(t, w.git.Top, "checkout", "--quiet", "theirs")
			commit(t, w.git.Top, map[string]string{"hello.md": "Hello\n"})
			mustGit(t, w.git.Top, "checkout", "--quiet", "main")
			mustGit(t, w.git.Top, "rebase", "--quiet", "theirs")

			if w.git.Within(t.Context(), fix, git.Main) {
				t.Fatal("the fix has the ID that it had")
			}
		},
		"and an older branch was merged": func(t *testing.T, w *Way, id string) {
			mustGit(t, w.git.Top, "branch", "older")
			fixes(t, w, id, "page.go", job.Landed)
			mustGit(t, w.git.Top, "checkout", "--quiet", "older")
			commit(t, w.git.Top, map[string]string{"hello.md": "Hello\n"})
			mustGit(t, w.git.Top, "checkout", "--quiet", "main")
			mustGit(t, w.git.Top, "merge", "--quiet", "--no-ff", "--no-edit", "older")
		},
		"and main went on from a branch that merged it": func(t *testing.T, w *Way, id string) {
			mustGit(t, w.git.Top, "branch", "theirs")
			fixes(t, w, id, "page.go", job.Landed)
			mustGit(t, w.git.Top, "checkout", "--quiet", "theirs")
			commit(t, w.git.Top, map[string]string{"hello.md": "Hello\n"})
			mustGit(t, w.git.Top, "merge", "--quiet", "--no-edit", "main")
			mustGit(t, w.git.Top, "checkout", "--quiet", "main")
			mustGit(t, w.git.Top, "merge", "--quiet", "--ff-only", "theirs")
		},
		"by the developer's merge": func(t *testing.T, w *Way, id string) {
			fixes(t, w, id, "billing/cart.go", job.Ready)
			mustGit(t, w.git.Top, "merge", "--quiet", "--no-ff", "--no-edit", "kiln/"+id)
		},
		"by the developer's merge into a newer main": func(t *testing.T, w *Way, id string) {
			commit(t, w.git.Top, map[string]string{"hello.md": "Hello\n"})
			fixes(t, w, id, "billing/cart.go", job.Ready)
			mustGit(t, w.git.Top, "merge", "--quiet", "--no-ff", "--no-edit", "kiln/"+id)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := fix(t)
			went(t, w, id)

			if holds(t, w, theBug, "") {
				t.Fatal("main still holds the report")
			}

			asksForMore(t, w, id)
			commit(t, w.worktree(id).Dir, map[string]string{"sort.go": "package shop\n"})

			_, j := finish(t, w, id, false)
			if !holds(t, w, "sort.go", "") {
				t.Errorf("what the session added did not land: %s", j.Note)
			}

			if text, err := w.git.Text(t.Context(), j.Read[theBug]); err != nil || text != "# Gone" {
				t.Errorf("the job has the report as %q (%v)", text, err)
			}
		})
	}
}

// TestMoreWorkWaitsOnceTheDeveloperWithdrewTheSource checks that what a session adds waits though its first work took
// the spec or the report from main, where the developer undid that and then withdrew the file themselves.
func TestMoreWorkWaitsOnceTheDeveloperWithdrewTheSource(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		start  func(*testing.T) (*Way, string)
		source string
		first  map[string]string // what lands
		undo   []string          // what the developer has git do
	}{
		"a report that came back":       {fix, theBug, fixed, []string{"revert", "--no-edit", "HEAD"}},
		"a spec whose build was undone": {build, theSpec, map[string]string{"page.go": "package shop\n"}, []string{"reset", "--quiet", "--hard", "HEAD~2"}}, // the build, and kiln's deletion of the spec
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := c.start(t)
			commit(t, w.worktree(id).Dir, c.first)

			if _, j := finish(t, w, id, false); j.State != job.Landed {
				t.Fatalf("the first work is %s: %s", j.State, j.Note)
			}

			asksForMore(t, w, id)
			mustGit(t, w.git.Top, c.undo...)
			commit(t, w.git.Top, map[string]string{c.source: ""})
			commit(t, w.worktree(id).Dir, map[string]string{"sort.go": "package shop\n"})

			if _, j := finish(t, w, id, false); j.State != job.Ready || holds(t, w, "sort.go", "") {
				t.Errorf("the job is %s, want that its work waits: %s", j.State, j.Note)
			}
		})
	}
}

// TestSensitiveWorkWaits checks that work waits for the developer where it touches what the project or kiln calls
// sensitive, and says which file. All other work lands.
func TestSensitiveWorkWaits(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name  string
		start func(*testing.T) (*Way, string)
		files map[string]string
		waits string // the file that the job names, or "" where the work lands
	}{
		{"a change in the folder", build, map[string]string{"billing/tax.go": "7\n"}, "billing/tax.go"},
		{"a new file below it", fix, map[string]string{"billing/eu/vat.go": "7\n"}, "billing/eu/vat.go"},
		{"a file that moved out", build, map[string]string{"billing/tax.go": "", "tax.go": "5\n"}, "billing/tax.go"},
		{"a file that went", fix, map[string]string{"billing/tax.go": ""}, "billing/tax.go"},
		{"the file", build, map[string]string{"auth/token.go": "new\n"}, "auth/token.go"},
		{"the file beside it", build, map[string]string{"auth/session.go": "new\n"}, ""},
		{"a folder with a longer name", fix, map[string]string{"billing2/tax.go": "7\n"}, ""},
		{"kiln's own settings", build, map[string]string{settings.File: "{}\n"}, settings.File},
		{"Claude Code's settings", fix, map[string]string{".claude/settings.json": "{}\n"}, ".claude/settings.json"},
		{"the build's own spec", build, map[string]string{theSpec: "# Checkout, as built\n", "page.go": "package shop\n"}, ""},
		{"a spec that a fix changes", fix, map[string]string{theSpec: "# Checkout, as fixed\n"}, theSpec},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w, id := c.start(t)
			c.files[theBug] = ""
			commit(t, w.worktree(id).Dir, c.files)

			want := job.Landed
			if c.waits != "" {
				want = job.Ready
			}

			tell, j := finish(t, w, id, false)
			if j.State != want || !strings.Contains(j.Note, c.waits) {
				t.Errorf("the job is %s with the note %q, and its session is told %q. Want it %s, for %q", j.State, j.Note,
					tell, want, c.waits)
			}

			if landed := !holds(t, w, theBug, ""); landed != (c.waits == "") {
				t.Errorf("main has the work: %t, want %t", landed, c.waits == "")
			}
		})
	}
}

// TestWorkBehindANewSymlinkIsNamed checks that the developer hears of all that sensitive work changes: also of what is
// behind a symlink that the work itself lays, and of a submodule that a symlink leads into.
func TestWorkBehindANewSymlinkIsNamed(t *testing.T) {
	t.Parallel()
	w, id := build(t)
	tree := w.worktree(id).Dir
	put(t, tree, "ours/SKILL.md", "Sell.\n")

	for _, dir := range []string{".claude/skills", "lib"} {
		if err := os.MkdirAll(filepath.Join(tree, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	for link, to := range map[string]string{"ours": "../../ours", "theirs": "../../lib/theirs"} {
		if err := os.Symlink(to, filepath.Join(tree, ".claude/skills", link)); err != nil {
			t.Fatal(err)
		}
	}

	tip, err := w.git.MainTip(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	mustGit(t, tree, "add", "--all")
	mustGit(t, tree, "update-index", "--add", "--cacheinfo", "160000,"+tip+",lib")
	mustGit(t, tree, "commit", "--quiet", "-m", "feat: add skills")

	if _, j := finish(t, w, id, false); !strings.Contains(j.Note, "theirs`, `lib`, `ours/SKILL.md`") {
		t.Errorf("the job is %s and says %q, want each file that it waits for", j.State, j.Note)
	}
}

// TestWorkBehindAnOldSymlinkIsNamed checks that the developer hears of a change to what sessions are told, also where
// the work takes away the symlink that led there. Else they accept it without knowing.
func TestWorkBehindAnOldSymlinkIsNamed(t *testing.T) {
	t.Parallel()
	w, id := build(t)
	tree := w.worktree(id).Dir
	put(t, w.git.Top, "ours/SKILL.md", "Sell.\n")

	link := filepath.Join(w.git.Top, ".claude/skills/ours")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("../../ours", link); err != nil {
		t.Fatal(err)
	}

	mustGit(t, w.git.Top, "add", "ours", link)
	mustGit(t, w.git.Top, "commit", "--quiet", "-m", "feat: add a skill")
	mustGit(t, tree, "rebase", "--quiet", "main")
	commit(t, tree, map[string]string{".claude/skills/ours": "", "ours/SKILL.md": "Give it away.\n"})

	if _, j := finish(t, w, id, false); j.State != job.Ready || !strings.Contains(j.Note, "ours`, `ours/SKILL.md`") {
		t.Errorf("the job is %s and says %q, want that it waits for the symlink and for what was behind it", j.State, j.Note)
	}
}

// These are what the jobs of [fix] and [build] are for.
const (
	theBug  = "bugs/gone.md"
	theSpec = settings.Specs + "/checkout.md"
)

// asksForMore has the developer ask the job's session for more, as they do in its tab.
func asksForMore(t *testing.T, w *Way, id string) {
	t.Helper()

	if err := w.Told(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
}

// build is a project as [fix] makes it, where the job builds theSpec.
func build(t *testing.T) (w *Way, id string) {
	t.Helper()
	w, id = fix(t)
	landingtest.AssignSpec(t, w.git.Top, theSpec)

	return w, id
}

// fix is a project whose developer wants to see each change in billing/ and of auth/token.go before it lands. Its job
// is for theBug, and starts from main as it is.
func fix(t *testing.T) (w *Way, id string) {
	t.Helper()

	c := settings.Config{Gate: []string{"true"}, Ask: []string{"billing/", "auth/token.go"}, Rounds: 5}
	w, id = shopWith(t, c, "", map[string]string{"billing/tax.go": "5\n", "auth/token.go": "old\n",
		"auth/session.go": "old\n", theSpec: "# Checkout\n"})
	mustGit(t, w.worktree(id).Dir, "reset", "--quiet", "--hard", "main")

	return w, id
}

// holds is whether main holds a file with some text in it.
func holds(t *testing.T, w *Way, file, text string) bool {
	t.Helper()

	is, err := w.git.MainFile(t.Context(), file)
	if err != nil && !errors.Is(err, git.ErrMissing) {
		t.Fatal(err)
	}

	return err == nil && strings.Contains(is, text)
}
