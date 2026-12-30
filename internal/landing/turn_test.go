package landing

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/landing/landingtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestAskedWhileAReviewRuns checks that what the developer asks for while one review runs in the background needs the
// other too, though that one starts after they asked, and before the session did any of it.
func TestAskedWhileAReviewRuns(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/legible", "/code-review"}}, "")
	tree := w.worktree(id).Dir

	commit(t, tree, fixed)

	err := errors.Join(w.RanSkill(t.Context(), id, "legible", "a1"), w.Told(t.Context(), id, true),
		w.RanSkill(t.Context(), id, "code-review", ""),
		w.book.Update(t.Context(), func(b *book.Book) error { jobIn(t, b, id).HeardBack("a1", true); return nil }))
	if err != nil {
		t.Fatal(err)
	}

	commit(t, tree, map[string]string{"menu.go": "package shop\n"})

	if tell, j := finish(t, w, id, false); !strings.Contains(tell, "/code-review") {
		t.Errorf("the job is %s and its session is told %q, want it to lack /code-review", j.State, tell)
	}
}

// TestEachReviewSeesAllWork checks that work lands once each review that the project names has seen it, whatever its
// session mends between two of them, and that what the developer asks for later needs each of them again.
func TestEachReviewSeesAllWork(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/legible", "/code-review medium"},
		Rounds: 5}, "")
	tree := w.worktree(id).Dir

	runs := func(skill string) {
		t.Helper()

		if err := w.RanSkill(t.Context(), id, skill, ""); err != nil {
			t.Fatal(err)
		}
	}
	lacks := func(when string, want ...string) {
		t.Helper()

		tell, j := finish(t, w, id, false)
		for _, review := range []string{"`/legible` on ", "`/code-review medium` on "} {
			if got := strings.Contains(tell, review); got != slices.Contains(want, review) {
				t.Errorf("%s, the job is %s and its session is told %q, want it to lack %q", when, j.State, tell, want)
			}
		}
	}

	commit(t, tree, fixed)
	runs("legible")
	commit(t, tree, map[string]string{"page.go": "package shop // mended\n"})
	lacks("after one review", "`/code-review medium` on ")

	// The second starts before the session did anything of what the developer asks for.
	if err := w.Told(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}

	runs("code-review")
	commit(t, tree, map[string]string{"menu.go": "package shop\n"})
	lacks("after more work", "`/legible` on ", "`/code-review medium` on ")

	for _, skill := range []string{"legible", "code-review"} {
		runs(skill)
		commit(t, tree, map[string]string{"menu.go": "package shop // mended after " + skill + "\n"})
	}

	if tell, j := finish(t, w, id, false); j.State != job.Landed {
		t.Errorf("after both reviews, the job is %s and its session is told %q, want it landed", j.State, tell)
	}
}

// TestFinishAsMainMoves checks that work passes the gate together with what the developer committed to main while the
// gate ran.
func TestFinishAsMainMoves(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	w, id := shop(t, settings.Config{}, "")
	move := "echo >> '" + ran + "'; cd '" + w.git.Top + "'; [ -e pay.go ] || { echo 'package shop' > pay.go; " +
		"git add pay.go; git commit --quiet -m 'feat: pay'; }"
	landingtest.CommitConfig(t, w.git.Top, settings.Config{Gate: []string{move}})
	commit(t, w.worktree(id).Dir, fixed)

	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	for _, file := range []string{"page.go", "pay.go"} {
		if _, err := w.git.MainFile(t.Context(), file); err != nil {
			t.Errorf("main lacks %s", file)
		}
	}

	if n := lines(t, ran); n != 2 {
		t.Errorf("the gate ran %d times, want once more after main moved", n)
	}
}

// TestFinishBesideAnotherBranch checks that work lands while the developer has another branch checked out, and leaves
// their files alone.
func TestFinishBesideAnotherBranch(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	mustGit(t, w.git.Top, "switch", "--quiet", "-c", "feature")
	commit(t, w.worktree(id).Dir, fixed)

	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	if _, err := w.git.MainFile(t.Context(), "page.go"); err != nil {
		t.Errorf("main lacks the work: %v", err)
	}

	if left, err := tryGit(t.Context(), w.git.Top, "status", "--porcelain", "--untracked-files=no"); err != nil || left != "" {
		t.Errorf("the checkout of the other branch has changed: %s (%v)", left, err)
	}
}

// TestFinishGivesUp checks that a session which tries something new each time is sent back no more often than the
// project allows.
func TestFinishGivesUp(t *testing.T) {
	t.Parallel()

	w, id := shop(t, settings.Config{Gate: []string{"false"}, Rounds: 2}, "")
	for i := range 3 {
		commit(t, w.worktree(id).Dir, map[string]string{"page.go": fmt.Sprintf("package shop // try %d\n", i)})

		tell, j := finish(t, w, id, false)
		if waits := i == 2; waits != (tell == "") || waits != (j.State == job.Stuck) {
			t.Errorf("after try %d the job is %s, and its session is told %q", i+1, j.State, tell)
		}
	}
}

// TestFinishKeepsOtherReports checks that only the reports which the session deleted go from main, whatever its commit
// says of others, and that the job's diff has them.
func TestFinishKeepsOtherReports(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, w.git.Top, map[string]string{"bugs/same.md": "# Same\n", "bugs/other.md": "# Other\n"})
	mustGit(t, w.worktree(id).Dir, "rebase", "--quiet", "main")

	err := w.book.Update(t.Context(), func(b *book.Book) error {
		read, err := w.git.Versions(t.Context(), git.Main, settings.Reports)
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Read = read })

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	commit(t, w.worktree(id).Dir, map[string]string{"page.go": "package shop\n", "bugs/gone.md": "", "bugs/same.md": ""})
	mustGit(t, w.worktree(id).Dir, "commit", "--quiet", "--amend", "-m",
		"fix: keep the page\n\nFixes only the first half of bugs/other.md.\n\nFixes: docs/bugs/other.md")

	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	if left, err := tryGit(t.Context(), w.git.Top, "ls-files", "bugs"); err != nil || left != "bugs/other.md" {
		t.Errorf("main holds the reports %q (%v), want only bugs/other.md", left, err)
	}

	log, err := w.book.Log()
	if err != nil {
		t.Fatal(err)
	}

	landed, _ := book.End(log, id, time.Time{})

	files, err := w.DiffOnMain(t.Context(), landed)
	if err != nil || len(files) != 3 || files[0].Name != "bugs/gone.md" || files[0].NewMode != "" {
		t.Errorf("the diff holds %+v (%v), want both reports deleted, and the page", files, err)
	}
}

// TestFinishKeepsTheDevelopersChanges checks that work waits where it would write over what the developer has not
// committed.
func TestFinishKeepsTheDevelopersChanges(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, w.worktree(id).Dir, fixed)
	put(t, w.git.Top, ".git/info/exclude", "page.go\n") // git writes over an ignored file, unless it is told not to
	put(t, w.git.Top, "page.go", "package mine\n")

	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Ready || !strings.Contains(j.Note, "page.go") {
		t.Errorf("the job is %s with the note %q, and its session is told %q", j.State, j.Note, tell)
	}

	mine := filepath.Join(w.git.Top, "page.go")
	if text, err := os.ReadFile(mine); err != nil || string(text) != "package mine\n" {
		t.Errorf("the developer's file holds %q (%v)", text, err)
	}

	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}

	if _, j := finish(t, w, id, true); j.State != job.Landed {
		t.Errorf("with the change gone, the accepted job is %s: %s", j.State, j.Note)
	}
}

// TestFinishKeepsWhatWasCalledOff checks that the rest of a fix waits where the developer deleted its report after a
// first part had landed and left that there.
func TestFinishKeepsWhatWasCalledOff(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "recheck: false\n")
	commit(t, w.worktree(id).Dir, map[string]string{"page.go": "package shop\n"})

	if _, j := finish(t, w, id, false); j.State != job.Landed {
		t.Fatalf("the first part is %s: %s", j.State, j.Note)
	}

	commit(t, w.git.Top, map[string]string{"bugs/gone.md": ""})
	commit(t, w.worktree(id).Dir, map[string]string{"more.go": "package shop\n"})

	if _, j := finish(t, w, id, false); j.State != job.Ready || !strings.Contains(j.Note, "bugs/gone.md") {
		t.Errorf("the job is %s: %s", j.State, j.Note)
	}
}

// TestFinishLands checks a job's way to main. It waits while its session has only words to show, and then its work
// lands, in the developer's checkout too.
func TestFinishLands(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"test -e page.go"}, Review: []settings.Review{"/code-review"}}, "")
	review(t, w, id)

	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Asks || j.Report() != said || len(j.Reviews) > 0 {
		t.Errorf("with no work, the job is %s and reports %q, its session is told %q, and a review of it counts: %t",
			j.State, j.Report(), tell, len(j.Reviews) > 0)
	}

	commit(t, w.worktree(id).Dir, fixed)
	review(t, w, id)

	tell, j := finish(t, w, id, false)
	if tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s and its session is told %q, want it landed", j.State, tell)
	}

	if tip, err := w.git.MainTip(t.Context()); err != nil || j.Commits[len(j.Commits)-1] != tip {
		t.Errorf("the job landed as %q, but main is at %q (%v)", j.Commits, tip, err)
	}

	if text, err := w.git.MainFile(t.Context(), "page.go"); err != nil || text+"\n" != fixed["page.go"] {
		t.Errorf("main holds page.go as %q (%v)", text, err)
	}

	if _, err := os.Stat(filepath.Join(w.git.Top, "page.go")); err != nil {
		t.Errorf("the checkout of main lacks the work: %v", err)
	}

	if _, err := os.Stat(filepath.Join(w.git.Top, "bugs", "gone.md")); err == nil {
		t.Error("the checkout of main still holds the report that the work deleted")
	}

	if len(j.Reviews) > 0 {
		t.Error("what the session does next would land without a review")
	}

	// The developer has the session review what landed. That is no review of what it does next.
	if why, err := w.TooEarly(t.Context(), id, "code-review"); err != nil || why != "" {
		t.Errorf("a review of landed work is refused with %q (%v)", why, err)
	}

	if err := w.RanSkill(t.Context(), id, "code-review", ""); err != nil {
		t.Error(err)
	}

	if j, err := w.book.Job(id); err != nil || len(j.Reviews) > 0 {
		t.Errorf("a review of what landed counts for what comes next (%v)", err)
	}

	// The session takes another turn that nobody asked for, as when a command of its own ended. Its tab stays open for
	// whoever reads that.
	if err := w.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Changed = time.Time{} })
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Landed || j.Changed.Before(start) {
		t.Errorf("after another turn the job is %s since %s and its session is told %q, want it landed just now",
			j.State, j.Changed, tell)
	}
}

// TestFinishLandsAfterAKill checks that a job is known as landed where kiln was killed right after it moved main.
func TestFinishLandsAfterAKill(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")

	before, err := w.git.MainTip(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	commit(t, w.worktree(id).Dir, fixed)
	mustGit(t, w.worktree(id).Dir, "rebase", "--quiet", "main")
	mustGit(t, w.git.Top, "merge", "--quiet", "--ff-only", "kiln/"+id)

	tip, err := w.git.MainTip(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	err = w.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.Base, j.Work, j.Moved, j.Passed, j.Lands = before, tip, tip, tip, tip
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, j := finish(t, w, id, false); j.State != job.Landed || !slices.Equal(j.Commits, []string{tip}) {
		t.Errorf("the job is %s with the commits %q, want it landed as %s", j.State, j.Commits, tip)
	}
}

// TestFinishLandsMoreAfterAKill checks that kiln knows the landing that it was killed at, though the developer told the
// session more before the next kiln looked. What the session added does not wait as if they had deleted the report.
func TestFinishLandsMoreAfterAKill(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, w.worktree(id).Dir, fixed)

	var before job.Facts

	// The landing itself is as real, and the book then forgets it.
	if _, before = finish(t, w, id, false); before.State != job.Landed {
		t.Fatalf("the job is %s: %s", before.State, before.Note)
	}

	err := w.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.State, j.Landed, j.Took, j.Root, j.Commits = job.Working, "", "", "", nil
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	commit(t, w.worktree(id).Dir, map[string]string{"more.go": "package shop\n"})

	if _, j := finish(t, w, id, false); j.State != job.Landed || len(j.Commits) != len(before.Commits)+1 {
		t.Errorf("the job is %s with the commits %q: %s", j.State, j.Commits, j.Note)
	}
}

// TestFinishLandsOnlyWhatPassed checks that main gets no commit that a session makes while the gate runs. Work that
// passes only with a file that main would lack does not land either.
func TestFinishLandsOnlyWhatPassed(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"echo 'package shop' > late.go; git add late.go; git commit -qm late"}}, "")
	commit(t, w.worktree(id).Dir, fixed)

	if _, j := finish(t, w, id, false); j.State != job.Landed {
		t.Fatalf("the job is %s: %s", j.State, j.Note)
	}

	if _, err := w.git.MainFile(t.Context(), "late.go"); err == nil {
		t.Error("main holds a commit that never passed the gate")
	}

	landingtest.CommitConfig(t, w.git.Top, settings.Config{Gate: []string{"touch made.go"}})
	commit(t, w.worktree(id).Dir, map[string]string{"page.go": "package shop // again\n"})

	if tell, _ := finish(t, w, id, false); !strings.Contains(tell, "made.go") {
		t.Errorf("the session is told %q, want the file that only its worktree holds", tell)
	}
}

// TestFinishSendsBack checks that main keeps out work that is not ready for it, and that the session is told why.
func TestFinishSendsBack(t *testing.T) {
	t.Parallel()

	pass := settings.Config{Gate: []string{"true"}}
	for _, c := range []struct {
		name   string
		config settings.Config
		work   func(t *testing.T, w *Way, tree string)
		want   string
	}{
		{"a change that is not committed", pass, func(t *testing.T, _ *Way, tree string) {
			commit(t, tree, fixed)
			put(t, tree, "notes.txt", "to do\n")
		}, "notes.txt"},
		{"no review", settings.Config{Gate: pass.Gate, Review: []settings.Review{"/code-review high"}}, func(t *testing.T, _ *Way, tree string) {
			commit(t, tree, fixed)
		}, "/code-review high"},
		{"a conflict with main", pass, func(t *testing.T, w *Way, tree string) {
			commit(t, tree, fixed)
			commit(t, w.git.Top, map[string]string{"page.go": "package other\n"})
		}, "page.go"},
		{"a gate that fails", settings.Config{Gate: []string{"true", "echo page.go:7 is wrong; exit 3"}},
			func(t *testing.T, _ *Way, tree string) { commit(t, tree, fixed) }, "page.go:7 is wrong"},
		{"a file that git ignores", settings.Config{Gate: []string{"test -e local.env"}}, func(t *testing.T, w *Way, tree string) {
			commit(t, tree, fixed)
			put(t, w.git.Top, ".git/info/exclude", "local.env\n")
			put(t, tree, "local.env", "KEY=1\n")
		}, "lacks the files that git ignores"},
		{"work on another branch", pass, func(t *testing.T, _ *Way, tree string) {
			mustGit(t, tree, "switch", "--quiet", "-c", "fix")
			commit(t, tree, fixed)
		}, "git checkout -B kiln/bugs-gone"},
		{"a rebase under way", pass, func(t *testing.T, w *Way, tree string) {
			commit(t, tree, fixed)
			commit(t, w.git.Top, map[string]string{"page.go": "package other\n"})

			if _, err := tryGit(t.Context(), tree, "rebase", "main"); err == nil {
				t.Fatal("the rebase met no conflict")
			}
		}, "git rebase --continue"},
		{"a bug that the check still finds", pass, func(t *testing.T, _ *Way, tree string) {
			commit(t, tree, map[string]string{"page.go": "package shop\n"})
		}, "bugs/gone.md"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w, id := shop(t, c.config, "")
			c.work(t, w, w.worktree(id).Dir)

			before, err := w.git.MainTip(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			left, err := tryGit(t.Context(), w.worktree(id).Dir, "status")
			if err != nil {
				t.Fatal(err)
			}

			start := time.Now()

			tell, j := finish(t, w, id, false)
			if !strings.Contains(tell, c.want) || j.State != job.Working || j.Rounds != 1 {
				t.Errorf("the job is %s after %d rounds, and its session is told %q. Want %q in that", j.State,
					j.Rounds, tell, c.want)
			}

			// It would else seem to have stopped, until its session hears that there is more to do.
			if j.Changed.Before(start) {
				t.Errorf("the job says that it last changed at %s, before its turn ended", j.Changed)
			}

			if after, err := w.git.MainTip(t.Context()); err != nil || after != before {
				t.Errorf("main moved from %s to %s (%v)", before, after, err)
			}

			if now, err := tryGit(t.Context(), w.worktree(id).Dir, "status"); err != nil || now != left {
				t.Errorf("the session left its worktree so:\n%s\nNow it says:\n%s (%v)", left, now, err)
			}

			// A session that hears the same again with nothing new to show for it will not get further by itself.
			if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Stuck {
				t.Errorf("the second time, the job is %s and its session is told %q. Want it to wait", j.State, tell)
			}
		})
	}
}

// TestFinishTogether checks that two jobs which finish at once take turns: both land, and each passes the gate once.
func TestFinishTogether(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	w, id := shop(t, settings.Config{Gate: []string{"echo >> '" + ran + "'; sleep 0.1"}}, "")
	other := "bugs-other"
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

	failed := make(chan error, 2)

	for _, id := range []string{id, other} {
		go func() {
			tell, err := w.EndTurn(t.Context(), id, said)
			if err == nil && tell != "" {
				err = errors.New(id + " is told " + tell)
			}

			failed <- err
		}()
	}

	if err := errors.Join(<-failed, <-failed); err != nil {
		t.Fatal(err)
	}

	for _, file := range []string{"page.go", "other.go"} {
		if _, err := w.git.MainFile(t.Context(), file); err != nil {
			t.Errorf("main lacks %s", file)
		}
	}

	if n := lines(t, ran); n != 2 {
		t.Errorf("the gate ran %d times for two jobs", n)
	}
}

// TestFinishWaitsForAnotherGit checks that work lands by itself where the developer commits to main in the same moment.
// Their git holds the lock of the checkout, and main has moved once it lets go.
func TestFinishWaitsForAnotherGit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	runs, held := filepath.Join(dir, "runs"), filepath.Join(dir, "held")
	w, id := shop(t, settings.Config{}, "")
	landingtest.CommitConfig(t, w.git.Top, settings.Config{Gate: []string{"touch '" + runs + "'; until [ -e '" + held + "' ]; do sleep 0.01; done"}})
	commit(t, w.worktree(id).Dir, fixed)
	// git runs this hook while it holds the lock, since the commit names a file.
	put(t, w.git.Top, ".git/hooks/pre-commit", "#!/bin/sh\ntouch '"+held+"'\nsleep 0.5\n")

	if err := os.Chmod(filepath.Join(w.git.Top, ".git/hooks/pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}

	// The developer commits while the gate runs. The gate itself cannot, since kiln ends what it leaves running.
	developer := exec.CommandContext(t.Context(), "sh", "-c", "until [ -e '"+runs+"' ]; do sleep 0.01; done; "+
		"echo 'package shop' >pay.go; git add pay.go; git commit -qm 'feat: pay' -- pay.go")

	developer.Dir, developer.Env = w.git.Top, git.OutsideHook(os.Environ())
	if err := developer.Start(); err != nil {
		t.Fatal(err)
	}

	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	if err := developer.Wait(); err != nil {
		t.Errorf("the developer's commit fails with %v", err)
	}

	for _, file := range []string{"page.go", "pay.go"} {
		if _, err := w.git.MainFile(t.Context(), file); err != nil {
			t.Errorf("main lacks %s", file)
		}
	}
}

// TestFinishWaitsForTheDeveloper checks that work of a monitor with ask lands once the developer accepts it. The gate
// does not run again on what it passed.
func TestFinishWaitsForTheDeveloper(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	w, id := shop(t, settings.Config{Gate: []string{"echo >> '" + ran + "'"}}, "ask: true\n")
	commit(t, w.worktree(id).Dir, fixed)

	if tell, j := finish(t, w, id, false); tell != "" || j.State != job.Ready || !slices.Equal(j.Reports, []string{said}) {
		t.Fatalf("the job is %s and says %q, and its session is told %q", j.State, j.Reports, tell)
	}

	if _, err := w.git.MainFile(t.Context(), "page.go"); err == nil {
		t.Fatal("the work is on main, and nobody accepted it")
	}

	if _, j := finish(t, w, id, true); j.State != job.Landed {
		t.Errorf("the accepted job is %s: %s", j.State, j.Note)
	}

	if n := lines(t, ran); n != 1 {
		t.Errorf("the gate ran %d times on one commit", n)
	}
}

// These are for each test here, under a short name.
var (
	fixed   = landingtest.Fixed
	commit  = landingtest.Commit
	jobIn   = landingtest.JobIn
	put     = landingtest.Put
	mustGit = landingtest.MustGit
	tryGit  = landingtest.Git
)

// said is what a session says last.
const said = "I fixed it."

// finish ends a turn of the job's session, or has the developer accept its work, and leaves its worktree there. The
// session hears what it is told.
func finish(t *testing.T, w *Way, id string, accepted bool) (tell string, j job.Facts) {
	t.Helper()

	if accepted {
		err := w.book.Update(t.Context(), func(b *book.Book) error {
			return jobIn(t, b, id).Accept()
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	tell, err := w.EndTurn(t.Context(), id, said)
	if err != nil {
		t.Fatal(err)
	}

	err = w.book.Update(t.Context(), func(b *book.Book) error { jobIn(t, b, id).Heard(tell); return nil })
	if err != nil {
		t.Fatal(err)
	}

	if j, err = w.book.Job(id); err != nil {
		t.Fatal(err)
	}

	return tell, j
}

func lines(t *testing.T, file string) int {
	t.Helper()

	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	return strings.Count(string(text), "\n")
}

// review notes that a job's session has what the project's only review found.
func review(t *testing.T, w *Way, id string) {
	t.Helper()

	if err := w.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.Reviews = map[string]*job.Review{"code-review": {Skill: "code-review"}}
		})

		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// shop is a project with these settings, and with a job at work.
func shop(t *testing.T, c settings.Config, keys string) (w *Way, id string) {
	t.Helper()
	return shopWith(t, c, keys, nil)
}

// shopWith is a [shop] whose main holds more files.
func shopWith(t *testing.T, c settings.Config, keys string, more map[string]string) (w *Way, id string) {
	t.Helper()
	top := landingtest.ConfiguredProject(t, c, keys, more)

	repo, err := git.Find(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	return New(repo, landingtest.Book(t, top)), landingtest.Job
}
