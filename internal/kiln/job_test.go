package kiln

import (
	"context"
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
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// aWait is less than the minute for which kiln waits for another git, and more than it needs without a lock.
const aWait = 15 * time.Second

// TestApprove checks that a spec gets to main as the project's commit hook leaves it, whichever way the hook fixes it.
// A hook that goes on refusing the spec is the error, in its own words.
func TestApprove(t *testing.T) {
	t.Parallel()

	const (
		spec = settings.Specs + "/checkout.md"
		fix  = "grep -q draft " + spec + " || exit 0; echo '# Checkout' >" + spec + "; "
	)
	for _, c := range []struct{ name, main, hook, want, fails string }{
		{"it fixes and refuses", "", fix + "exit 1", "# Checkout", ""},
		{"it fixes, stages and refuses", "", fix + "git add " + spec + "; exit 1", "# Checkout", ""},
		{"it fixes and stages", "", fix + "git add " + spec, "# Checkout", ""},
		{"it goes back to what main holds", "# Checkout\n", fix + "exit 1", "# Checkout", ""},
		{"it refuses", "# Old\n", "echo 'no owner'; exit 1", "# Old", "no owner"},
		{"it fixes, and still refuses", "# Old\n",
			"grep -q draft " + spec + " || { echo 'no owner'; exit 1; }; " + fix + "exit 1",
			"# Old", "no owner"},
		{"it never has enough", "# Old\n", "echo more >>" + spec + "; echo 'no owner'; exit 1", "# Old", "no owner"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			r, _ := repoWithJob(t)
			if c.main != "" {
				commit(t, r.Top, map[string]string{spec: c.main})
			}

			hook := filepath.Join(r.Top, ".git", "hooks", "pre-commit")
			if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+c.hook+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}

			put(t, r.Top, spec, "# Checkout, a draft\n")

			err := r.approve(t.Context(), "checkout", spec)
			if c.fails == "" && err != nil || c.fails != "" && (err == nil || !strings.Contains(err.Error(), c.fails)) {
				t.Errorf("it gives %v, want the error %q", err, c.fails)
			}

			if got, err := r.git.MainFile(t.Context(), spec); err != nil || got != c.want {
				t.Errorf("main holds %q (%v), want %q", got, err, c.want)
			}

			left, err := runGit(t.Context(), r.Top, "status", "--porcelain", "--", spec)
			if err != nil || c.fails == "" && left != "" {
				t.Errorf("the main checkout is left with %q (%v)", left, err)
			}
		})
	}
}

// TestApproveLeavesWhatMainHolds checks that a spec that main holds needs nothing of git's index, which another git may
// have locked. git add would also refuse a spec in a folder that the project ignores.
func TestApproveLeavesWhatMainHolds(t *testing.T) {
	t.Parallel()

	const spec = settings.Specs + "/checkout.md"

	r, _ := repoWithJob(t)
	commit(t, r.Top, map[string]string{spec: "# Checkout\n"})
	put(t, r.Top, ".git/index.lock", "")

	ctx, cancel := context.WithTimeout(t.Context(), aWait)
	defer cancel()

	if err := r.approve(ctx, "checkout", spec); err != nil {
		t.Error(err)
	}
}

// TestBuild checks that kiln build commits the spec, and nothing else that the developer has staged. The session runs
// at the effort of its agent. Once the developer changes the spec, the next build tells the same session of it.
func TestBuild(t *testing.T) {
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{pluginDir + "/agents/builder.md": "---\neffort: high\n---\nBuild it.\n"})
	log := rextest.Fake(t, `case "$1" in session|send) exit 3 ;; run|new) echo '{"block_ids":["block:2"]}' ;; esac`)
	spec := settings.Specs + "/checkout.md"

	put(t, r.Top, "mine.go", "package mine\n")
	run(t, r.Top, "add", "mine.go")

	for _, c := range []struct{ text, told string }{
		{"# Checkout", "KILN_EFFORT=high"},
		{"# Checkout, as the developer changed it", "a version of .kiln/specs/checkout.md that you have not read"},
	} {
		put(t, r.Top, spec, c.text+"\n")

		if ran, err := os.ReadFile(log); strings.Contains(string(ran), c.told) {
			t.Fatalf("before the build of %q, Rex has run (%v):\n%s", c.text, err, ran)
		}

		if _, err := r.Build(t.Context(), "checkout"); err != nil {
			t.Fatal(err)
		}

		if got, err := r.git.MainFile(t.Context(), spec); err != nil || got != c.text {
			t.Errorf("main holds the spec as %q (%v), want %q", got, err, c.text)
		}

		if ran, err := os.ReadFile(log); err != nil || !strings.Contains(string(ran), c.told) {
			t.Errorf("the build of %q ran this in Rex (%v), want %q in it:\n%s", c.text, err, c.told, ran)
		}
	}

	if _, err := r.git.MainFile(t.Context(), "mine.go"); err == nil {
		t.Error("main holds what the developer had only staged")
	}

	if _, err := r.Build(t.Context(), "checkout"); err == nil {
		t.Error("a build of a spec that did not change starts a second session")
	}
}

// TestDoneIsLeftAlone checks that a monitor does not start a session again on what a session found nothing to do for.
func TestDoneIsLeftAlone(t *testing.T) {
	r, id := repoWithJob(t)
	if err := r.Done(t.Context(), id, "it works as meant"); err != nil {
		t.Fatal(err)
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if j := jobIn(t, b, id).Facts(); j.State != job.Done || j.Said != "it works as meant" {
		t.Errorf("the job is %s and says %q, want it done with its reason", j.State, j.Said)
	}

	if left := b.Watch("bugs").Dropped; !slices.Contains(left, "bugs/gone.md") {
		t.Errorf("the monitor leaves %q alone, want bugs/gone.md among them", left)
	}

	if _, err := r.git.MainFile(t.Context(), "bugs/gone.md"); err == nil {
		t.Error("main still holds the report that needs no fix")
	}
}

// TestDoneKeepsTheSpec checks that no session can end a build in a way that takes a spec from main which nobody built.
func TestDoneKeepsTheSpec(t *testing.T) {
	t.Parallel()
	r, id := repoWithJob(t)
	commit(t, r.Top, map[string]string{settings.Specs + "/checkout.md": "# Checkout\n"})

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.From, j.Item, j.Spec, j.Source = "checkout", "", true, settings.Specs+"/checkout.md"
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.Done(t.Context(), id, "it works already"); err != nil {
		t.Fatal(err)
	}

	if _, err := r.git.MainFile(t.Context(), settings.Specs+"/checkout.md"); err != nil {
		t.Errorf("main lacks the spec: %v", err)
	}
}

// TestDoneKeepsWork checks that a session cannot end its job as done while its worktree holds work. A report that it
// deleted would then stay on main, and the monitor would find it again.
func TestDoneKeepsWork(t *testing.T) {
	r, id := repoWithJob(t)
	report := filepath.Join(r.Tree(id), "bugs", "gone.md")
	if err := os.Remove(report); err != nil {
		t.Fatal(err)
	}

	if err := r.Done(t.Context(), id, "gone already"); err == nil {
		t.Error("Done took a job whose worktree holds a deleted report")
	}

	run(t, r.Tree(id), "commit", "--quiet", "--all", "-m", "docs: delete the report")

	if err := r.Done(t.Context(), id, "gone already"); err == nil {
		t.Error("Done took a job whose branch holds a commit that main lacks")
	}
}

// TestFirst checks that a session that never started is still told its job, whatever opens its tab again.
func TestFirst(t *testing.T) {
	for _, c := range []struct{ session, words, want string }{
		{"", "", "Fix it."},
		{"", cutOff, "Fix it."},
		{"", "Hurry.", "Fix it.\n\nHurry."},
		{"abc", "", ""},
		{"abc", cutOff, cutOff},
	} {
		j := job.Facts{Prompt: "Fix it.", Session: c.session}
		if got := first(&j, c.words); got != c.want {
			t.Errorf("the session %q, opened with %q, is told %q, want %q", c.session, c.words, got, c.want)
		}
	}
}

// TestReview checks that a session is asked for the review that kiln.json names.
func TestReview(t *testing.T) {
	c := settings.Config{Review: "/code-review medium"}
	build := job.Task{From: "checkout", Spec: true, Source: settings.Specs + "/checkout.md"}
	fix := job.Task{From: "bugs"}

	got, want := askReview(c, "abc", fix), "`code-review` on it with the args `medium abc...HEAD`."
	if !strings.Contains(got, want) {
		t.Errorf("a fix is told %q, want %q in it", got, want)
	}

	if got, want := askReview(c, "abc", build), settings.Specs+"/checkout.md"; !strings.Contains(got, want) {
		t.Errorf("a build is told %q, want its spec %s in it", got, want)
	}
}

// TestRevive checks that kiln goes on with a session only once Rex says that its tab is gone, and in a worktree. A
// second session would work against the first, and one without a worktree would change the developer's checkout.
func TestRevive(t *testing.T) {
	for _, c := range []struct {
		name, inspect string
		opens         bool
	}{{"no answer", "exit 1", false}, {"a tab that is open", "echo '{}'", false}, {"a closed tab", "exit 3", true}} {
		t.Run(c.name, func(t *testing.T) {
			r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")

			err := r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block = "block:1" })
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := os.Remove(filepath.Join(r.Tree(id), ".git")); err != nil {
				t.Fatal(err)
			}

			rextest.Fake(t, `case "$1" in session) `+c.inspect+` ;; run|new) echo '{"block_ids":["block:2"]}' ;; esac`)

			if err := r.revive(t.Context()); (err != nil) != (c.inspect == "exit 1") {
				t.Errorf("revive returns %v", err)
			}

			b, err := r.book.Read()
			if err != nil {
				t.Fatal(err)
			}

			if opened := jobIn(t, b, id).Facts().Block == "block:2"; opened != c.opens {
				t.Errorf("a tab was opened: %t, want %t", opened, c.opens)
			}

			if c.opens && !r.worktree(id).Exists() {
				t.Error("the session has no worktree")
			}
		})
	}
}

// TestSettle checks that a job that is over goes with its tab and its worktree, unless that holds work.
func TestSettle(t *testing.T) {
	t.Parallel()

	for _, work := range []bool{false, true} {
		r, id := repoWithJob(t)
		if work {
			commit(t, r.Tree(id), fixed)
		}

		if err := r.book.Update(t.Context(), func(b *book.Book) error {
			jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.State = job.Landed })
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		if err := r.Settle(t.Context()); err != nil {
			t.Fatal(err)
		}

		b, err := r.book.Read()
		if err != nil {
			t.Fatal(err)
		}

		if j, _ := b.Facts(id); (j != nil) != work || work && j.State != job.Stuck || r.worktree(id).Exists() != work {
			t.Errorf("with work left: %t, the job is %v, and its worktree is there: %t", work, j, r.worktree(id).Exists())
		}
	}
}

// TestSettleDoesNotWait checks that a lock of git's holds up no look of the board, which settles first. The job goes at
// a later look, once the lock is gone.
func TestSettleDoesNotWait(t *testing.T) {
	t.Parallel()

	r, id := repoWithJob(t)
	if err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.State = job.Landed })
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	lock := filepath.Join(r.Top, ".git", job.Branch(id)+".lock")
	put(t, r.Top, ".git/"+job.Branch(id)+".lock", "")

	ctx, cancel := context.WithTimeout(t.Context(), aWait)
	defer cancel()

	if err := r.Settle(ctx); err == nil || ctx.Err() != nil {
		t.Errorf("with a lock, it gives %v, and waited for it: %t", err, ctx.Err() != nil)
	}

	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}

	if err := r.Settle(t.Context()); err != nil {
		t.Fatal(err)
	}

	if b, err := r.book.Read(); err != nil || len(b.Jobs()) != 0 {
		t.Errorf("with the lock gone, the job is still there: %v (%v)", b.Jobs(), err)
	}
}

// jobIn returns a job of the book, for a test to change.
func jobIn(t *testing.T, b *book.Book, id string) *job.Job {
	t.Helper()

	j, err := b.Job(id)
	if err != nil {
		t.Fatal(err)
	}

	return j
}

// repoWithJob makes a repository with one bug report, and a job of the monitor bugs at work on it.
func repoWithJob(t *testing.T) (r *Repo, id string) {
	t.Helper()
	top := t.TempDir()
	run(t, top, "init", "--quiet", "-b", "main")
	run(t, top, "config", "user.name", "Test")
	run(t, top, "config", "user.email", "test@example.com")
	run(t, top, "config", "commit.gpgsign", "false")

	if err := os.MkdirAll(filepath.Join(top, "bugs"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(top, "bugs", "gone.md"), []byte("# Gone\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	run(t, top, "add", "--all")
	run(t, top, "commit", "--quiet", "-m", "docs: report a bug")

	r, err := Open(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(r.AwaitDetached)

	id = "bugs-gone"
	run(t, top, "worktree", "add", "--quiet", "-b", "kiln/"+id, r.Tree(id), "main")

	read, err := r.git.Versions(t.Context(), git.Main, settings.Reports)
	if err != nil {
		t.Fatal(err)
	}

	err = r.book.Update(t.Context(), func(b *book.Book) error {
		b.Add(jobtest.New(t, job.Facts{ID: id, From: "bugs", Item: "bugs/gone.md", Source: "bugs/gone.md", State: job.Working, Read: read}))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return r, id
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()

	if _, err := runGit(t.Context(), dir, args...); err != nil {
		t.Fatal(err)
	}
}

// runGit runs git as the developer or a session does.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// A commit hook runs the tests with GIT_DIR set, and git would then change the repository of the commit.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })

	var failed strings.Builder

	cmd.Stderr = &failed

	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %q: %w: %s%s", args, err, failed.String(), out)
	}

	return strings.TrimSuffix(string(out), "\n"), nil
}
