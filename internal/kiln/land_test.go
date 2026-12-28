package kiln

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestLandingGoesOnAfterAKill checks that work lands once where kiln was killed in its gate. Nothing that this gate
// started still runs in the next one. The session's worktree stays as it was throughout.
func TestLandingGoesOnAfterAKill(t *testing.T) {
	t.Parallel()
	first := filepath.Join(t.TempDir(), "first")
	// The program is in a group of its own, as mise puts each task. What started it prints for as long as that runs, and
	// so ends by itself where the test stops too soon.
	gate := fmt.Sprintf("if [ -e '%[1]s' ]; then ! kill -0 $(cat '%[1]s'); exit; fi; set -m; sleep 60 & "+
		"echo $! >'%[1]s.new'; mv '%[1]s.new' '%[1]s'; while kill -0 $!; do echo; sleep 0.01; done", first)
	r, id := shop(t, settings.Config{Gate: []string{gate}}, "")
	commit(t, r.Tree(id), fixed)

	work, err := runGit(t.Context(), r.Tree(id), "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	err = r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Lands = work })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	killed := exec.CommandContext(t.Context(), self, "land", id)
	killed.Dir = r.Top
	if err := killed.Start(); err != nil {
		t.Fatal(err)
	}

	until(t, "the gate runs", func() bool { _, err := os.Stat(first); return err == nil })

	if err := killed.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = killed.Wait()

	if err := r.Settle(t.Context()); err != nil {
		t.Fatal(err)
	}

	until(t, "the job is over, or stuck", func() bool {
		j, err := r.Job(id)
		return err == nil && j.Lands == ""
	})

	j, err := r.Job(id)
	if err != nil || j.State != job.Landed || len(j.Commits) != 1 {
		t.Errorf("the job is %s with the commits %q (%v): %s", j.State, j.Commits, err, j.Note)
	}

	if now, err := runGit(t.Context(), r.Tree(id), "rev-parse", "HEAD"); err != nil || now != work {
		t.Errorf("the session's branch is at %s, and it left it at %s (%v)", now, work, err)
	}
}

// TestLandsWhatIsNew checks what of a session's work comes to main after a landing. main moved before that landing, so
// the session's branch does not hold the commits that main got.
func TestLandsWhatIsNew(t *testing.T) {
	t.Parallel()
	amend := func(t *testing.T, tree string, files map[string]string) {
		t.Helper()
		commit(t, tree, files)
		run(t, tree, "reset", "--quiet", "--soft", "HEAD^")
		run(t, tree, "commit", "--quiet", "--amend", "--no-edit")
	}

	revert := func(t *testing.T, r *Repo) {
		t.Helper()
		run(t, r.Top, "revert", "--no-commit", "HEAD")
		run(t, r.Top, "rm", "--quiet", "--force", "bugs/gone.md")
		run(t, r.Top, "commit", "--quiet", "-m", "revert: take it back")
	}

	for _, c := range []struct {
		name  string
		more  func(t *testing.T, r *Repo, tree string)
		holds map[string]string // what main holds then of each file, or "" for none
		lands int               // how many commits main gets
	}{
		{"one commit more", func(t *testing.T, _ *Repo, tree string) {
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n"}, 1},
		{"an amended commit", func(t *testing.T, _ *Repo, tree string) {
			amend(t, tree, map[string]string{"b.go": "b, amended\n"})
		}, map[string]string{"a.go": "a\n", "b.go": "b, amended\n"}, 1},
		{"a file less in a commit", func(t *testing.T, _ *Repo, tree string) {
			amend(t, tree, map[string]string{"b.go": ""})
		}, map[string]string{"a.go": "a\n", "b.go": ""}, 1},
		{"all in one new commit", func(t *testing.T, r *Repo, tree string) {
			commit(t, tree, map[string]string{"b.go": "", "c.go": "c\n"})
			run(t, tree, "reset", "--quiet", "--soft", "main~2")
			run(t, tree, "commit", "--quiet", "-m", "feat: all of it", "--date", "2001-01-01T00:00:00")
		}, map[string]string{"a.go": "a\n", "b.go": "", "c.go": "c\n"}, 1},
		{"what the developer reverted", func(t *testing.T, r *Repo, tree string) {
			revert(t, r)
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "", "b.go": "", "c.go": "c\n"}, 1},
		{"that, after a merge of main", func(t *testing.T, r *Repo, tree string) {
			revert(t, r)
			run(t, tree, "merge", "--quiet", "--no-edit", "main")
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "", "b.go": "", "c.go": "c\n"}, 1},
		{"what they reverted since a merge of main", func(t *testing.T, r *Repo, tree string) {
			commit(t, r.Top, map[string]string{"late.go": "late\n"})
			run(t, tree, "merge", "--quiet", "--no-edit", "main")
			run(t, r.Top, "revert", "--no-edit", "HEAD")
			commit(t, tree, map[string]string{"c.go": "c\n"})
		}, map[string]string{"a.go": "a\n", "late.go": "", "c.go": "c\n"}, 1},
		{"that, after a rebase", func(t *testing.T, r *Repo, tree string) {
			revert(t, r)
			commit(t, tree, map[string]string{"c.go": "c\n"})
			run(t, tree, "rebase", "--quiet", "main")
		}, map[string]string{"a.go": "", "b.go": "", "c.go": "c\n"}, 1},
		{"a new start from an older main", func(t *testing.T, r *Repo, tree string) {
			run(t, tree, "reset", "--quiet", "--hard", "main~2")
			commit(t, tree, map[string]string{"c.go": "c\n"})
			// A session takes longer than this test, which may write both commits within a second.
			run(t, tree, "commit", "--quiet", "--amend", "--no-edit", "--date", "2001-01-01T00:00:00")
		}, map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n", "other.go": "other\n"}, 1},
		{"a merge that resolved a conflict", func(t *testing.T, r *Repo, tree string) {
			commit(t, r.Top, map[string]string{"a.go": "a of main\n"})
			commit(t, tree, map[string]string{"a.go": "a of the session\n"})

			if _, err := runGit(t.Context(), tree, "merge", "main"); err == nil {
				t.Fatal("the merge met no conflict")
			}

			commit(t, tree, map[string]string{"a.go": "a of both\n"})
		}, map[string]string{"a.go": "a of both\n", "b.go": "b\n"}, 1},
		{"nothing", func(*testing.T, *Repo, string) {}, map[string]string{"a.go": "a\n", "b.go": "b\n"}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
			tree := r.Tree(id)
			run(t, tree, "reset", "--quiet", "--hard", "main")
			commit(t, r.Top, map[string]string{"other.go": "other\n"})
			commit(t, tree, map[string]string{"a.go": "a\n", "b.go": "b\n", "bugs/gone.md": ""})

			if tell, j := finish(t, r, id, false); j.State != job.Landed {
				t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
			}

			c.more(t, r, tree)

			before, err := r.git.MainTip(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			head, err := runGit(t.Context(), tree, "rev-parse", "HEAD")
			if err != nil {
				t.Fatal(err)
			}

			if tell, j := finish(t, r, id, false); j.State != job.Landed {
				t.Errorf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
			}

			for file, want := range c.holds {
				got, err := r.git.MainFile(t.Context(), file)
				if want == "" && err == nil || strings.TrimSuffix(want, "\n") != got {
					t.Errorf("main holds %s as %q, want %q", file, got, want)
				}
			}

			if got, err := r.git.Commits(t.Context(), before, git.Main); err != nil || len(got) != c.lands {
				t.Errorf("main got %d commits, want %d (%v)", len(got), c.lands, err)
			}

			if now, err := runGit(t.Context(), tree, "rev-parse", "HEAD"); err != nil || now != head {
				t.Errorf("the session's branch moved from %s to %s (%v)", head, now, err)
			}

			if _, j := finish(t, r, id, false); j.State != job.Landed {
				t.Errorf("at the next turn, with nothing new, the job is %s", j.State)
			}

			if now, err := r.git.Commits(t.Context(), before, git.Main); err != nil || len(now) != c.lands {
				t.Errorf("the same work landed twice: %d commits (%v)", len(now), err)
			}
		})
	}
}

// TestLandsWhatWasTakenBack checks that a commit goes from main which landed and that the session then dropped, also
// where main got that very commit.
func TestLandsWhatWasTakenBack(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	tree := r.Tree(id)
	run(t, tree, "reset", "--quiet", "--hard", "main")
	commit(t, tree, fixed)
	commit(t, tree, map[string]string{"extra.go": "package shop\n"})

	if _, j := finish(t, r, id, false); j.State != job.Landed {
		t.Fatalf("the job is %s: %s", j.State, j.Note)
	}

	run(t, tree, "reset", "--quiet", "--hard", "HEAD^")
	finish(t, r, id, false)

	if _, err := r.git.MainFile(t.Context(), "extra.go"); err == nil {
		t.Error("main still holds what the session took back")
	}

	if _, err := r.git.MainFile(t.Context(), "page.go"); err != nil {
		t.Errorf("main lacks what the session kept: %v", err)
	}
}

// TestTheGateKeepsWhatHolds checks that a gate finds the files that git ignores as the one before it left them. The
// others are as old as they were. Tools go by both to tell what they need not do again.
func TestTheGateKeepsWhatHolds(t *testing.T) {
	t.Parallel()
	seen := filepath.Join(t.TempDir(), "seen")
	r, id := shop(t, settings.Config{Gate: []string{"[ -e cache ] || touch -t 200101010000 cache same.go; " +
		"find . -name cache -o -name same.go ! -newer cache >>'" + seen + "'"}}, "")
	put(t, r.Top, ".git/info/exclude", "cache\n")
	commit(t, r.Top, map[string]string{"same.go": "same\n"})

	const other = "bugs-other"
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

	for _, id := range []string{id, other} {
		if tell, j := finish(t, r, id, false); j.State != job.Landed {
			t.Fatalf("%s is %s (%s), and its session is told %q", id, j.State, j.Note, tell)
		}
	}

	if n := lines(t, seen); n != 4 {
		t.Errorf("the two gates found %d of the files as they were, want each of 2 twice", n)
	}
}

// until waits for something that another process does.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()

	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("it takes more than 20 seconds until %s", what)
		}
	}
}
