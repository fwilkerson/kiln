package kiln

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/landing/landingtest"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestASpecIsReadThoughRexFailed checks that kiln deletes no spec that its build has not read, where kiln tried to tell
// the session that the spec changed, and could not.
func TestASpecIsReadThoughRexFailed(t *testing.T) {
	t.Parallel()

	const (
		id   = "größe" // which names the branch and the worktree too, and git quotes such a name
		spec = settings.Specs + "/" + id + ".md"
	)

	for name, tell := range map[string]func(r *Repo, j job.Facts) error{
		"for a build": func(r *Repo, _ job.Facts) error {
			_, err := r.Build(t.Context(), id)
			return err
		},
		"for an accept": func(r *Repo, j job.Facts) error { return r.Accept(t.Context(), j) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _ := shop(t, settings.Config{Gate: []string{"true"}, Ask: []string{"billing/"}, Rounds: 5}, "")
			fails := filepath.Join(t.TempDir(), "fails")
			playRex(t, r, "[ ! -e '"+fails+`' ] || exit 1; case "$1" in run|new) echo '{"block_ids":["block:2"]}' ;; esac`)
			put(t, r.Top, spec, "# Checkout\n")

			if _, err := r.Build(t.Context(), id); err != nil {
				t.Fatal(err)
			}

			commit(t, r.Tree(id), map[string]string{"billing/tax.go": "package billing\n"})
			hears(t, r, id, claudetest.Stops(said))

			j, err := r.Job(id)
			if err != nil || j.State != job.Ready {
				t.Fatalf("the build is %s: %s (%v)", j.State, j.Note, err)
			}

			commit(t, r.Top, map[string]string{spec: "# Checkout, with gifts\n"})
			put(t, filepath.Dir(fails), "fails", "")

			if err := tell(r, j); err == nil {
				t.Fatal("nothing says that the session heard nothing")
			}

			if err := os.Remove(fails); err != nil {
				t.Fatal(err)
			}

			mustGit(t, r.Tree(id), "rebase", "--quiet", "main") // for reasons of its own

			if got := hears(t, r, id, claudetest.Stops(said)); !strings.Contains(got, spec+" that you have not read") {
				t.Errorf("kiln answers %q, want that the spec changed", got)
			}

			if text, err := r.git.MainFile(t.Context(), spec); err != nil || text != "# Checkout, with gifts" {
				t.Errorf("main holds the spec as %q (%v), though nobody built what is new", text, err)
			}
		})
	}
}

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

			left, err := tryGit(t.Context(), r.Top, "status", "--porcelain", "--", spec)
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
// at the effort of its agent, and may do nothing that only the coordinator may. Once the developer changes the spec, the next build tells the same session of it.
func TestBuild(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"},
		Coordinator: settings.Coordinator{Allow: []string{"Push main"}}}, "")
	commit(t, r.Top, map[string]string{pluginDir + "/agents/builder.md": "---\neffort: high\n---\nBuild it.\n"})
	log := playRex(t, r, `case "$1" in send) exit 3 ;; run|new) echo '{"block_ids":["block:2"]}' ;; esac`)
	spec := settings.Specs + "/checkout.md"

	put(t, r.Top, "mine.go", "package mine\n")
	mustGit(t, r.Top, "add", "mine.go")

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

	if ran, err := os.ReadFile(log); err != nil || !strings.Contains(string(ran), `KILN_SETTINGS={"statusLine":`) {
		t.Errorf("Rex has run this (%v), want a status line in KILN_SETTINGS, or kiln knows no cost:\n%s", err, ran)
	} else if strings.Contains(string(ran), "Push main") {
		t.Errorf("a job hears what the coordinator may do:\n%s", ran)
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
	t.Parallel()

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
	t.Parallel()

	r, id := repoWithJob(t)
	report := filepath.Join(r.Tree(id), "bugs", "gone.md")
	if err := os.Remove(report); err != nil {
		t.Fatal(err)
	}

	if err := r.Done(t.Context(), id, "gone already"); err == nil {
		t.Error("Done took a job whose worktree holds a deleted report")
	}

	mustGit(t, r.Tree(id), "commit", "--quiet", "--all", "-m", "docs: delete the report")

	if err := r.Done(t.Context(), id, "gone already"); err == nil {
		t.Error("Done took a job whose branch holds a commit that main lacks")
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

// aWait is less than the minute for which kiln waits for another git, and more than it needs without a lock.
const aWait = 15 * time.Second

// aPlugin is a file of kiln's plugin, which stands for all of it.
var aPlugin = map[string]string{pluginDir + "/a": "a\n"}

// setenv sets a variable for r and for each kiln that it starts.
func (r *Repo) setenv(name, value string) { r.env = append(slices.Clone(r.env), name+"="+value) }

// addPlugin commits [aPlugin] to main, unless main has a plugin.
func addPlugin(t *testing.T, top string) {
	t.Helper()

	if _, err := os.Stat(filepath.Join(top, pluginDir)); err != nil {
		commit(t, top, aPlugin)
	}
}

// config commits kiln.json to main, which then holds kiln's plugin too.
func config(t *testing.T, r *Repo, c settings.Config) {
	t.Helper()
	landingtest.CommitConfig(t, r.Top, c)
	addPlugin(t, r.Top)
}

// opened opens the repository in a folder.
func opened(t *testing.T, top string) *Repo {
	t.Helper()

	r, err := Open(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(r.AwaitDetached)

	return r
}

// playRex has a script stand in for rex, for r and for each kiln that it starts. The script and the log are as
// [rextest.Fake] has them.
func playRex(t *testing.T, r *Repo, script string) (log string) {
	t.Helper()

	dir, log := rextest.Fake(t, script)
	r.rex = rex.NewServerOf(filepath.Join(dir, "rex"))
	r.setenv("PATH", dir+string(os.PathListSeparator)+r.env.get("PATH"))

	return log
}

// repoWithJob is [landingtest.Project], with the ID of its job.
func repoWithJob(t *testing.T) (r *Repo, id string) {
	t.Helper()
	return opened(t, landingtest.Project(t)), landingtest.Job
}

// shop is [landingtest.ConfiguredProject], where main holds kiln's plugin too.
func shop(t *testing.T, c settings.Config, keys string) (r *Repo, id string) {
	t.Helper()
	top := landingtest.ConfiguredProject(t, c, keys, aPlugin)

	return opened(t, top), landingtest.Job
}
