package kiln

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// fixed is what a session does that fixes the bug of [repoWithJob].
var fixed = map[string]string{"page.go": "package shop\n", "bugs/gone.md": ""}

// said is what a session says last.
const said = "I fixed it."

// TestFinishAsMainMoves checks that work passes the gate together with what the developer committed to main while the
// gate ran.
func TestFinishAsMainMoves(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	r, id := shop(t, settings.Config{}, "")
	move := "echo >> '" + ran + "'; cd '" + r.Top + "'; [ -e pay.go ] || { echo 'package shop' > pay.go; " +
		"git add pay.go; git commit --quiet -m 'feat: pay'; }"
	config(t, r, settings.Config{Gate: []string{move}})
	commit(t, r.Tree(id), fixed)

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	for _, file := range []string{"page.go", "pay.go"} {
		if _, err := r.git.MainFile(t.Context(), file); err != nil {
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
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	run(t, r.Top, "switch", "--quiet", "-c", "feature")
	commit(t, r.Tree(id), fixed)

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	if _, err := r.git.MainFile(t.Context(), "page.go"); err != nil {
		t.Errorf("main lacks the work: %v", err)
	}

	if left, err := runGit(t.Context(), r.Top, "status", "--porcelain", "--untracked-files=no"); err != nil || left != "" {
		t.Errorf("the checkout of the other branch has changed: %s (%v)", left, err)
	}
}

// TestFinishGivesUp checks that a session which tries something new each time is sent back no more often than the
// project allows.
func TestFinishGivesUp(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"false"}, Rounds: 2}, "")
	for i := range 3 {
		commit(t, r.Tree(id), map[string]string{"page.go": fmt.Sprintf("package shop // try %d\n", i)})

		tell, j := finish(t, r, id, false)
		if waits := i == 2; waits != (tell == "") || waits != (j.State == job.Stuck) {
			t.Errorf("after try %d the job is %s, and its session is told %q", i+1, j.State, tell)
		}
	}
}

// TestFinishKeepsOtherReports checks that only the reports which the session deleted go from main, whatever its commit
// says of others.
func TestFinishKeepsOtherReports(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{"bugs/same.md": "# Same\n", "bugs/other.md": "# Other\n"})
	run(t, r.Tree(id), "rebase", "--quiet", "main")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		read, err := r.git.Versions(t.Context(), git.Main, settings.Reports)
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Read = read })

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	commit(t, r.Tree(id), map[string]string{"page.go": "package shop\n", "bugs/gone.md": "", "bugs/same.md": ""})
	run(t, r.Tree(id), "commit", "--quiet", "--amend", "-m",
		"fix: keep the page\n\nFixes only the first half of bugs/other.md.\n\nFixes: docs/bugs/other.md")

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	if left, err := runGit(t.Context(), r.Top, "ls-files", "bugs"); err != nil || left != "bugs/other.md" {
		t.Errorf("main holds the reports %q (%v), want only bugs/other.md", left, err)
	}
}

// TestFinishKeepsTheDevelopersChanges checks that work waits where it would write over what the developer has not
// committed.
func TestFinishKeepsTheDevelopersChanges(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Tree(id), fixed)
	put(t, r.Top, ".git/info/exclude", "page.go\n") // git writes over an ignored file, unless it is told not to
	put(t, r.Top, "page.go", "package mine\n")

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Ready || !strings.Contains(j.Note, "page.go") {
		t.Errorf("the job is %s with the note %q, and its session is told %q", j.State, j.Note, tell)
	}

	mine := filepath.Join(r.Top, "page.go")
	if text, err := os.ReadFile(mine); err != nil || string(text) != "package mine\n" {
		t.Errorf("the developer's file holds %q (%v)", text, err)
	}

	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}

	if _, j := finish(t, r, id, true); j.State != job.Landed {
		t.Errorf("with the change gone, the accepted job is %s: %s", j.State, j.Note)
	}
}

// TestFinishKeepsWhatWasCalledOff checks that the rest of a fix waits where the developer deleted its report after a
// first part had landed and left that there.
func TestFinishKeepsWhatWasCalledOff(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "recheck: false\n")
	commit(t, r.Tree(id), map[string]string{"page.go": "package shop\n"})

	if _, j := finish(t, r, id, false); j.State != job.Landed {
		t.Fatalf("the first part is %s: %s", j.State, j.Note)
	}

	commit(t, r.Top, map[string]string{"bugs/gone.md": ""})
	commit(t, r.Tree(id), map[string]string{"more.go": "package shop\n"})

	if _, j := finish(t, r, id, false); j.State != job.Ready || !strings.Contains(j.Note, "bugs/gone.md") {
		t.Errorf("the job is %s: %s", j.State, j.Note)
	}
}

// TestFinishLands checks a job's way to main. It waits while its session has only words to show, and then its work
// lands, in the developer's checkout too.
func TestFinishLands(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"test -e page.go"}, Review: "/code-review"}, "")
	review(t, r, id)

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Asks || j.Report() != said || j.Reviewed != nil {
		t.Errorf("with no work, the job is %s and reports %q, its session is told %q, and a review of it counts: %t",
			j.State, j.Report(), tell, j.Reviewed != nil)
	}

	commit(t, r.Tree(id), fixed)
	review(t, r, id)

	tell, j := finish(t, r, id, false)
	if tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s and its session is told %q, want it landed", j.State, tell)
	}

	if tip, err := r.git.MainTip(t.Context()); err != nil || j.Commits[len(j.Commits)-1] != tip {
		t.Errorf("the job landed as %q, but main is at %q (%v)", j.Commits, tip, err)
	}

	if text, err := r.git.MainFile(t.Context(), "page.go"); err != nil || text+"\n" != fixed["page.go"] {
		t.Errorf("main holds page.go as %q (%v)", text, err)
	}

	if _, err := os.Stat(filepath.Join(r.Top, "page.go")); err != nil {
		t.Errorf("the checkout of main lacks the work: %v", err)
	}

	if _, err := os.Stat(filepath.Join(r.Top, "bugs", "gone.md")); err == nil {
		t.Error("the checkout of main still holds the report that the work deleted")
	}

	if j.Reviewed != nil {
		t.Error("what the session does next would land without a review")
	}

	// The developer has the session review what landed. That is no review of what it does next.
	for _, event := range []claudetest.Event{claudetest.Tries("code-review"), claudetest.Uses("code-review")} {
		var out bytes.Buffer
		if err := r.Hook(t.Context(), id, strings.NewReader(event.String()), &out); err != nil || out.Len() > 0 {
			t.Errorf("kiln answers %s of a review of landed work with %q (%v)", event, out.String(), err)
		}
	}

	if j, err := r.Job(id); err != nil || j.Reviewed != nil {
		t.Errorf("a review of what landed counts for what comes next (%v)", err)
	}

	// The session takes another turn that nobody asked for, as when a command of its own ended. Its tab stays open for
	// whoever reads that.
	if err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Changed = time.Time{} })
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Landed || time.Since(j.Changed) > settles {
		t.Errorf("after another turn the job is %s since %s and its session is told %q, want it landed just now",
			j.State, j.Changed, tell)
	}
}

// TestFinishLandsAfterAKill checks that a job is known as landed where kiln was killed right after it moved main.
func TestFinishLandsAfterAKill(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")

	before, err := r.git.MainTip(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	commit(t, r.Tree(id), fixed)
	run(t, r.Tree(id), "rebase", "--quiet", "main")
	run(t, r.Top, "merge", "--quiet", "--ff-only", "kiln/"+id)

	tip, err := r.git.MainTip(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	err = r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.Base, j.Work, j.Moved, j.Passed, j.Lands = before, tip, tip, tip, tip
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, j := finish(t, r, id, false); j.State != job.Landed || !slices.Equal(j.Commits, []string{tip}) {
		t.Errorf("the job is %s with the commits %q, want it landed as %s", j.State, j.Commits, tip)
	}
}

// TestFinishLandsMoreAfterAKill checks that kiln knows the landing that it was killed at, though the developer told the
// session more before the next kiln looked. What the session added does not wait as if they had deleted the report.
func TestFinishLandsMoreAfterAKill(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Tree(id), fixed)

	var before job.Facts

	// The landing itself is as real, and the book then forgets it.
	if _, before = finish(t, r, id, false); before.State != job.Landed {
		t.Fatalf("the job is %s: %s", before.State, before.Note)
	}

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.State, j.Landed, j.Took, j.Root, j.Commits = job.Working, "", "", "", nil
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	commit(t, r.Tree(id), map[string]string{"more.go": "package shop\n"})

	if _, j := finish(t, r, id, false); j.State != job.Landed || len(j.Commits) != len(before.Commits)+1 {
		t.Errorf("the job is %s with the commits %q: %s", j.State, j.Commits, j.Note)
	}
}

// TestFinishLandsOnlyWhatPassed checks that main gets no commit that a session makes while the gate runs. Work that
// passes only with a file that main would lack does not land either.
func TestFinishLandsOnlyWhatPassed(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"echo 'package shop' > late.go; git add late.go; git commit -qm late"}}, "")
	commit(t, r.Tree(id), fixed)

	if _, j := finish(t, r, id, false); j.State != job.Landed {
		t.Fatalf("the job is %s: %s", j.State, j.Note)
	}

	if _, err := r.git.MainFile(t.Context(), "late.go"); err == nil {
		t.Error("main holds a commit that never passed the gate")
	}

	config(t, r, settings.Config{Gate: []string{"touch made.go"}})
	commit(t, r.Tree(id), map[string]string{"page.go": "package shop // again\n"})

	if tell, _ := finish(t, r, id, false); !strings.Contains(tell, "made.go") {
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
		work   func(t *testing.T, r *Repo, tree string)
		want   string
	}{
		{"a change that is not committed", pass, func(t *testing.T, _ *Repo, tree string) {
			commit(t, tree, fixed)
			put(t, tree, "notes.txt", "to do\n")
		}, "notes.txt"},
		{"no review", settings.Config{Gate: pass.Gate, Review: "/code-review high"}, func(t *testing.T, _ *Repo, tree string) {
			commit(t, tree, fixed)
		}, "/code-review high"},
		{"a conflict with main", pass, func(t *testing.T, r *Repo, tree string) {
			commit(t, tree, fixed)
			commit(t, r.Top, map[string]string{"page.go": "package other\n"})
		}, "page.go"},
		{"a gate that fails", settings.Config{Gate: []string{"true", "echo page.go:7 is wrong; exit 3"}},
			func(t *testing.T, _ *Repo, tree string) { commit(t, tree, fixed) }, "page.go:7 is wrong"},
		{"a file that git ignores", settings.Config{Gate: []string{"test -e local.env"}}, func(t *testing.T, r *Repo, tree string) {
			commit(t, tree, fixed)
			put(t, r.Top, ".git/info/exclude", "local.env\n")
			put(t, tree, "local.env", "KEY=1\n")
		}, "lacks the files that git ignores"},
		{"work on another branch", pass, func(t *testing.T, _ *Repo, tree string) {
			run(t, tree, "switch", "--quiet", "-c", "fix")
			commit(t, tree, fixed)
		}, "git checkout -B kiln/bugs-gone"},
		{"a rebase under way", pass, func(t *testing.T, r *Repo, tree string) {
			commit(t, tree, fixed)
			commit(t, r.Top, map[string]string{"page.go": "package other\n"})

			if _, err := runGit(t.Context(), tree, "rebase", "main"); err == nil {
				t.Fatal("the rebase met no conflict")
			}
		}, "git rebase --continue"},
		{"a bug that the check still finds", pass, func(t *testing.T, _ *Repo, tree string) {
			commit(t, tree, map[string]string{"page.go": "package shop\n"})
		}, "bugs/gone.md"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, c.config, "")
			c.work(t, r, r.Tree(id))

			before, err := r.git.MainTip(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			left, err := runGit(t.Context(), r.Tree(id), "status")
			if err != nil {
				t.Fatal(err)
			}

			tell, j := finish(t, r, id, false)
			if !strings.Contains(tell, c.want) || j.State != job.Working || j.Rounds != 1 {
				t.Errorf("the job is %s after %d rounds, and its session is told %q. Want %q in that", j.State,
					j.Rounds, tell, c.want)
			}

			// It would else seem to have stopped, until its session hears that there is more to do.
			if ago := time.Since(j.Changed); ago > time.Minute {
				t.Errorf("the job says that it last changed %s ago", ago)
			}

			if after, err := r.git.MainTip(t.Context()); err != nil || after != before {
				t.Errorf("main moved from %s to %s (%v)", before, after, err)
			}

			if now, err := runGit(t.Context(), r.Tree(id), "status"); err != nil || now != left {
				t.Errorf("the session left its worktree so:\n%s\nNow it says:\n%s (%v)", left, now, err)
			}

			// A session that hears the same again with nothing new to show for it will not get further by itself.
			if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Stuck {
				t.Errorf("the second time, the job is %s and its session is told %q. Want it to wait", j.State, tell)
			}
		})
	}
}

// TestFinishTogether checks that two jobs which finish at once take turns: both land, and each passes the gate once.
func TestFinishTogether(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	r, id := shop(t, settings.Config{Gate: []string{"echo >> '" + ran + "'; sleep 0.1"}}, "")
	other := "bugs-other"
	run(t, r.Top, "worktree", "add", "--quiet", "-b", "kiln/"+other, r.Tree(other), "main")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		b.Add(jobtest.New(t, job.Facts{ID: other, From: "bugs", Item: "other", State: job.Working}))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	commit(t, r.Tree(id), fixed)
	commit(t, r.Tree(other), map[string]string{"other.go": "package shop\n"})

	failed := make(chan error, 2)

	for _, id := range []string{id, other} {
		go func() {
			tell, err := r.finish(t.Context(), id, said)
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
		if _, err := r.git.MainFile(t.Context(), file); err != nil {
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
	held := filepath.Join(t.TempDir(), "held")
	r, id := shop(t, settings.Config{}, "")
	config(t, r, settings.Config{Gate: []string{"cd '" + r.Top + "'; [ ! -e pay.go ] || exit 0; echo 'package shop' > pay.go; " +
		"git add pay.go; git commit -qm 'feat: pay' -- pay.go >/dev/null 2>&1 & " +
		"until [ -e '" + held + "' ]; do sleep 0.01; done"}})
	commit(t, r.Tree(id), fixed)
	// git runs this hook while it holds the lock, since the commit names a file.
	put(t, r.Top, ".git/hooks/pre-commit", "#!/bin/sh\ntouch '"+held+"'\nsleep 0.5\n")

	if err := os.Chmod(filepath.Join(r.Top, ".git/hooks/pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Landed {
		t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
	}

	for _, file := range []string{"page.go", "pay.go"} {
		if _, err := r.git.MainFile(t.Context(), file); err != nil {
			t.Errorf("main lacks %s", file)
		}
	}
}

// TestFinishWaitsForTheDeveloper checks that work of a monitor with ask lands once the developer accepts it. The gate
// does not run again on what it passed.
func TestFinishWaitsForTheDeveloper(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	r, id := shop(t, settings.Config{Gate: []string{"echo >> '" + ran + "'"}}, "ask: true\n")
	commit(t, r.Tree(id), fixed)

	if tell, j := finish(t, r, id, false); tell != "" || j.State != job.Ready || j.Said != said {
		t.Fatalf("the job is %s and says %q, and its session is told %q", j.State, j.Said, tell)
	}

	if _, err := r.git.MainFile(t.Context(), "page.go"); err == nil {
		t.Fatal("the work is on main, and nobody accepted it")
	}

	if _, j := finish(t, r, id, true); j.State != job.Landed {
		t.Errorf("the accepted job is %s: %s", j.State, j.Note)
	}

	if n := lines(t, ran); n != 1 {
		t.Errorf("the gate ran %d times on one commit", n)
	}
}

// commit writes files in a checkout and commits them. It deletes those with no text.
func commit(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, text := range files {
		if text == "" {
			run(t, dir, "rm", "--quiet", name)
			continue
		}

		put(t, dir, name, text)
		run(t, dir, "add", name)
	}

	run(t, dir, "commit", "--quiet", "-m", "chore: change files")
}

// config commits kiln.json to main, and a file of kiln's plugin, which stands for all of it.
func config(t *testing.T, r *Repo, c settings.Config) {
	t.Helper()

	c.Rounds = max(c.Rounds, 1)

	text, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}

	commit(t, r.Top, map[string]string{".kiln/kiln.json": string(text), pluginDir + "/a": "a\n"})
}

// finish ends a turn of the job's session, or has the developer accept its work, and leaves its worktree there. The
// session hears what it is told.
func finish(t *testing.T, r *Repo, id string, accepted bool) (tell string, j job.Facts) {
	t.Helper()

	if accepted {
		err := r.book.Update(t.Context(), func(b *book.Book) error {
			jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Accepted = j.Held })
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	tell, err := r.finish(t.Context(), id, said)
	if err != nil {
		t.Fatal(err)
	}

	if err := r.noteHeard(t.Context(), id, tell); err != nil {
		t.Fatal(err)
	}

	if j, err = r.Job(id); err != nil {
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

func put(t *testing.T, dir, name, text string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// review notes that a job's session has what the project's review found.
func review(t *testing.T, r *Repo, id string) {
	t.Helper()

	if err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Reviewed = &job.Review{} })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// shop is [repoWithJob] with the settings of a project and of its monitor bugs, which main got after the job started.
func shop(t *testing.T, c settings.Config, keys string) (r *Repo, id string) {
	t.Helper()
	r, id = repoWithJob(t)
	config(t, r, c)
	commit(t, r.Top, map[string]string{
		settings.Monitors + "/bugs.md": "---\ncheck: git ls-files 'bugs/*.md'\neach: line\n" + keys + "---\nFix {{found}}.\n",
	})

	return r, id
}
