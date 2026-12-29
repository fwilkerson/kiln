package landing

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/landing/landingtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestAReportThatChangedIsReadBeforeItGoes checks that no report goes from main in a version that the session has not
// read. A commit may delete it, or kiln done may end its job.
func TestAReportThatChangedIsReadBeforeItGoes(t *testing.T) {
	t.Parallel()

	const other = "bugs/other.md"
	for name, c := range map[string]struct {
		report string
		rebase bool // for reasons of its own
	}{
		"its own": {theBug, false}, "its own, after a rebase": {theBug, true}, "one that came later": {other, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := fix(t)
			tree := w.worktree(id).Dir
			commit(t, tree, fixed)
			// git stops at a report that changed on main and that the session deleted, which then deletes it again.
			rebase := func() {
				if _, err := tryGit(t.Context(), tree, "rebase", "--quiet", "main"); err != nil {
					mustGit(t, tree, "rm", "--quiet", c.report)
					mustGit(t, tree, "-c", "core.editor=true", "rebase", "--continue")
				}
			}

			commit(t, w.git.Top, map[string]string{c.report: "# Gone\n\nAnd another one.\n"})

			if c.rebase {
				rebase()
			}

			if c.report == other {
				commit(t, tree, map[string]string{other: ""})
			}

			if tell, _ := finish(t, w, id, false); !strings.Contains(tell, c.report) || !holds(t, w, c.report, "another one") {
				t.Errorf("the report went unread, or the session is told %q", tell)
			}

			commit(t, w.git.Top, map[string]string{c.report: "# Gone\n\nAnd a third.\n"})

			if tell, _ := finish(t, w, id, false); !strings.Contains(tell, c.report) {
				t.Errorf("once the report changed again, the session is told %q", tell)
			}

			rebase()
			finish(t, w, id, false)

			if !holds(t, w, "page.go", "") || holds(t, w, c.report, "") {
				t.Error("once the session read what is new, the work is not on main, or the report still is")
			}
		})
	}

	t.Run("kiln done", func(t *testing.T) {
		t.Parallel()
		w, id := fix(t)
		commit(t, w.git.Top, map[string]string{theBug: "# Gone\n\nAnd another one.\n"})

		tell, err := w.NothingToLand(t.Context(), id, "it works as meant")
		if err != nil || !strings.Contains(tell, theBug) || !holds(t, w, theBug, "another one") {
			t.Errorf("the report went unread, or the session is told %q (%v)", tell, err)
		}

		if tell, err := w.NothingToLand(t.Context(), id, "it works as meant"); err != nil || tell != "" ||
			holds(t, w, theBug, "") {
			t.Errorf("once the session read what is new, it cannot end its job: %q (%v)", tell, err)
		}
	})
}

// TestASpecThatChangedIsReadBeforeItGoes checks that kiln deletes no spec that its build has not read.
func TestASpecThatChangedIsReadBeforeItGoes(t *testing.T) {
	t.Parallel()
	w, id := build(t)
	tree := w.worktree(id).Dir
	commit(t, w.git.Top, map[string]string{theSpec: "# Checkout, with gifts\n"})

	// The second time, the session was told to read the spec, but its branch still holds the old one.
	for _, file := range []string{"page.go", "sort.go"} {
		commit(t, tree, map[string]string{file: "package shop\n"})

		if tell, _ := finish(t, w, id, false); !strings.Contains(tell, theSpec+" that you have not read") {
			t.Errorf("with %s, the session is told %q, want that the spec changed", file, tell)
		}

		if holds(t, w, file, "") || !holds(t, w, theSpec, "gifts") {
			t.Errorf("%s landed, or the spec went, though nobody built what is new", file)
		}
	}

	mustGit(t, tree, "rebase", "--quiet", "main")
	commit(t, tree, map[string]string{"gift.go": "package shop\n"})
	finish(t, w, id, false)

	if !holds(t, w, "gift.go", "") || holds(t, w, theSpec, "") {
		t.Error("once the session built what is new, the work is not on main, or the spec still is")
	}
}

// TestLandsWhatIsNew checks what of a session's work comes to main after a landing. main moved before that landing, so
// the session's branch does not hold the commits that main got.
func TestLandsWhatIsNew(t *testing.T) {
	t.Parallel()
	amend := func(t *testing.T, tree string, files map[string]string) {
		t.Helper()
		commit(t, tree, files)
		mustGit(t, tree, "reset", "--quiet", "--soft", "HEAD^")
		mustGit(t, tree, "commit", "--quiet", "--amend", "--no-edit")
	}

	revert := func(t *testing.T, w *Way) {
		t.Helper()
		mustGit(t, w.git.Top, "revert", "--no-commit", "HEAD")
		mustGit(t, w.git.Top, "rm", "--quiet", "--force", "bugs/gone.md")
		mustGit(t, w.git.Top, "commit", "--quiet", "-m", "revert: take it back")
	}

	for _, c := range []struct {
		name  string
		more  func(t *testing.T, w *Way, tree string)
		holds map[string]string // what main holds then of each file, or "" for none
		lands int               // how many commits main gets
	}{
		{"one commit more", func(t *testing.T, _ *Way, tree string) {
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n"}, 1},
		{"an amended commit", func(t *testing.T, _ *Way, tree string) {
			amend(t, tree, map[string]string{"b.go": "b, amended\n"})
		}, map[string]string{"a.go": "a\n", "b.go": "b, amended\n"}, 1},
		{"a file less in a commit", func(t *testing.T, _ *Way, tree string) {
			amend(t, tree, map[string]string{"b.go": ""})
		}, map[string]string{"a.go": "a\n", "b.go": ""}, 1},
		{"all in one new commit", func(t *testing.T, w *Way, tree string) {
			commit(t, tree, map[string]string{"b.go": "", "c.go": "c\n"})
			mustGit(t, tree, "reset", "--quiet", "--soft", "main~2")
			mustGit(t, tree, "commit", "--quiet", "-m", "feat: all of it", "--date", "2001-01-01T00:00:00")
		}, map[string]string{"a.go": "a\n", "b.go": "", "c.go": "c\n"}, 1},
		{"what the developer reverted", func(t *testing.T, w *Way, tree string) {
			revert(t, w)
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "", "b.go": "", "c.go": "c\n"}, 1},
		{"that, after a merge of main", func(t *testing.T, w *Way, tree string) {
			revert(t, w)
			mustGit(t, tree, "merge", "--quiet", "--no-edit", "main")
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "", "b.go": "", "c.go": "c\n"}, 1},
		{"what they reverted since a merge of main", func(t *testing.T, w *Way, tree string) {
			commit(t, w.git.Top, map[string]string{"late.go": "late\n"})
			mustGit(t, tree, "merge", "--quiet", "--no-edit", "main")
			mustGit(t, w.git.Top, "revert", "--no-edit", "HEAD")
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "a\n", "late.go": "", "c.go": "c\n"}, 1},
		{"that, after a rebase", func(t *testing.T, w *Way, tree string) {
			revert(t, w)
			commit(t, tree, map[string]string{"c.go": "c\n"})
			mustGit(t, tree, "rebase", "--quiet", "main")
		}, map[string]string{"a.go": "", "b.go": "", "c.go": "c\n"}, 1},
		{"a new start from an older main", func(t *testing.T, w *Way, tree string) {
			mustGit(t, tree, "reset", "--quiet", "--hard", "main~2")
			commit(t, tree, map[string]string{"c.go": "c\n"})
			// A session takes longer than this test, which may write both commits within a second.
			mustGit(t, tree, "commit", "--quiet", "--amend", "--no-edit", "--date", "2001-01-01T00:00:00")
		}, map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n", "other.go": "other\n"}, 1},
		{"a merge that resolved a conflict", func(t *testing.T, w *Way, tree string) {
			commit(t, w.git.Top, map[string]string{"a.go": "a of main\n"})
			commit(t, tree, map[string]string{"a.go": "a of the session\n"})

			if _, err := tryGit(t.Context(), tree, "merge", "main"); err == nil {
				t.Fatal("the merge met no conflict")
			}

			commit(t, tree, map[string]string{"a.go": "a of both\n"})
		}, map[string]string{"a.go": "a of both\n", "b.go": "b\n"}, 1},
		{"nothing", func(*testing.T, *Way, string) {}, map[string]string{"a.go": "a\n", "b.go": "b\n"}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
			tree := w.worktree(id).Dir
			mustGit(t, tree, "reset", "--quiet", "--hard", "main")
			commit(t, w.git.Top, map[string]string{"other.go": "other\n"})
			commit(t, tree, map[string]string{"a.go": "a\n", "b.go": "b\n", "bugs/gone.md": ""})

			if tell, j := finish(t, w, id, false); j.State != job.Landed {
				t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
			}

			c.more(t, w, tree)

			before, err := w.git.MainTip(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			head, err := tryGit(t.Context(), tree, "rev-parse", "HEAD")
			if err != nil {
				t.Fatal(err)
			}

			if tell, j := finish(t, w, id, false); j.State != job.Landed {
				t.Errorf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
			}

			for file, want := range c.holds {
				got, err := w.git.MainFile(t.Context(), file)
				if want == "" && err == nil || strings.TrimSuffix(want, "\n") != got {
					t.Errorf("main holds %s as %q, want %q", file, got, want)
				}
			}

			if got, err := w.git.Commits(t.Context(), before, git.Main); err != nil || len(got) != c.lands {
				t.Errorf("main got %d commits, want %d (%v)", len(got), c.lands, err)
			}

			if now, err := tryGit(t.Context(), tree, "rev-parse", "HEAD"); err != nil || now != head {
				t.Errorf("the session's branch moved from %s to %s (%v)", head, now, err)
			}

			if _, j := finish(t, w, id, false); j.State != job.Landed {
				t.Errorf("at the next turn, with nothing new, the job is %s", j.State)
			}

			if now, err := w.git.Commits(t.Context(), before, git.Main); err != nil || len(now) != c.lands {
				t.Errorf("the same work landed twice: %d commits (%v)", len(now), err)
			}
		})
	}
}

// TestLandsWhatWasTakenBack checks that a commit goes from main which landed and that the session then dropped, also
// where main got that very commit.
func TestLandsWhatWasTakenBack(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	tree := w.worktree(id).Dir
	mustGit(t, tree, "reset", "--quiet", "--hard", "main")
	commit(t, tree, fixed)
	commit(t, tree, map[string]string{"extra.go": "package shop\n"})

	if _, j := finish(t, w, id, false); j.State != job.Landed {
		t.Fatalf("the job is %s: %s", j.State, j.Note)
	}

	mustGit(t, tree, "reset", "--quiet", "--hard", "HEAD^")
	finish(t, w, id, false)

	if _, err := w.git.MainFile(t.Context(), "extra.go"); err == nil {
		t.Error("main still holds what the session took back")
	}

	if _, err := w.git.MainFile(t.Context(), "page.go"); err != nil {
		t.Errorf("main lacks what the session kept: %v", err)
	}
}

// TestMoreWorkIsJudgedBesideAnEditedSpec checks that kiln leaves the spec to the work that comes next, where the
// developer merged a build and went on. A change to it that they have not committed keeps no work from its gate.
func TestMoreWorkIsJudgedBesideAnEditedSpec(t *testing.T) {
	t.Parallel()
	w, id := build(t)
	commit(t, w.worktree(id).Dir, map[string]string{"billing/tax.go": "7\n"})

	if _, j := finish(t, w, id, false); j.State != job.Ready {
		t.Fatalf("the build is %s: %s", j.State, j.Note)
	}

	mustGit(t, w.git.Top, "merge", "--quiet", "--no-ff", "--no-edit", "kiln/"+id)
	put(t, w.git.Top, theSpec, "# Checkout, with gifts\n")
	asksForMore(t, w, id)
	commit(t, w.worktree(id).Dir, map[string]string{"sort.go": "package shop\n"})

	if _, j := finish(t, w, id, false); j.State != job.Ready {
		t.Errorf("the job is %s, want that it can be accepted: %s", j.State, j.Note)
	}
}

// TestTheGateKeepsWhatHolds checks that a gate finds the files that git ignores as the one before it left them. The
// others are as old as they were. Tools go by both to tell what they need not do again.
func TestTheGateKeepsWhatHolds(t *testing.T) {
	t.Parallel()
	seen := filepath.Join(t.TempDir(), "seen")
	w, id := shop(t, settings.Config{Gate: []string{"[ -e cache ] || touch -t 200101010000 cache same.go; " +
		"find . -name cache -o -name same.go ! -newer cache >>'" + seen + "'"}}, "")
	put(t, w.git.Top, ".git/info/exclude", "cache\n")
	commit(t, w.git.Top, map[string]string{"same.go": "same\n"})

	const other = "bugs-other"
	mustGit(t, w.git.Top, "worktree", "add", "--quiet", "-b", "kiln/"+other, w.worktree(other).Dir, "main")

	err := w.book.Update(t.Context(), func(b *book.Book) error {
		b.Add(jobtest.New(t, job.Facts{ID: other, From: "bugs", Item: "other", State: job.Working}))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	commit(t, w.worktree(id).Dir, fixed)
	commit(t, w.worktree(other).Dir, map[string]string{"other.go": "package shop\n"})

	for _, id := range []string{id, other} {
		if tell, j := finish(t, w, id, false); j.State != job.Landed {
			t.Fatalf("%s is %s (%s), and its session is told %q", id, j.State, j.Note, tell)
		}
	}

	if n := lines(t, seen); n != 4 {
		t.Errorf("the two gates found %d of the files as they were, want each of 2 twice", n)
	}
}

// TestWorkOnAnyNameLands checks that a spec or a report whose name git would quote goes from main with its work.
func TestWorkOnAnyNameLands(t *testing.T) {
	t.Parallel()

	for source, work := range map[string]map[string]string{
		".kiln/specs/größe.md": {"size.go": "package shop\n"},
		"bugs/größe.md":        {"size.go": "package shop\n", "bugs/größe.md": ""},
	} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			w, id := fix(t)
			tree := w.worktree(id).Dir
			commit(t, w.git.Top, map[string]string{source: "# Sizes\n"})
			mustGit(t, tree, "rebase", "--quiet", "main")

			if settings.Under(source, settings.Specs) {
				landingtest.AssignSpec(t, w.git.Top, source)
			} else {
				isFor(t, w, id, source)
			}

			commit(t, tree, work)

			if tell, j := finish(t, w, id, false); !holds(t, w, "size.go", "") || holds(t, w, source, "") {
				t.Errorf("main lacks the work, or still holds %s. The job is %s (%s), and its session is told %q", source,
					j.State, j.Note, tell)
			}
		})
	}
}

// isFor has a job be for another report, which its session read as main holds it.
func isFor(t *testing.T, w *Way, id, report string) {
	t.Helper()

	err := w.book.Update(t.Context(), func(b *book.Book) error {
		read, err := w.git.Versions(t.Context(), git.Main, settings.Reports)
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Item, j.Source, j.Read = report, report, read })

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
