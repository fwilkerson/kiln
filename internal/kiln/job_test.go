package kiln

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestAccept checks the end of a spec. Accepting twice does not retire a spec that nobody tried, and a retirement that
// main refuses can be tried again.
func TestAccept(t *testing.T) {
	t.Parallel()
	r, id := shop(t, Config{Gate: []string{"true"}}, "")
	spec := specs + "/checkout.md"
	commit(t, r.Top, map[string]string{spec: "# Checkout\n"})
	err := r.update(t.Context(), func(b *book) error {
		b.Jobs[id].From, b.Jobs[id].Spec = "checkout", true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	commit(t, r.Tree(id), map[string]string{".claude/settings.json": "{}\n"})
	if _, j := finish(t, r, id, false); j.State != Ready {
		t.Fatalf("the job is %s: %s", j.State, j.Note)
	}

	now := func() Job {
		t.Helper()
		j, err := r.Job(id)
		if err != nil {
			t.Fatal(err)
		}

		return j
	}

	ready := now()
	if err := r.Accept(t.Context(), ready); err != nil {
		t.Fatal(err)
	}

	if err := r.Accept(t.Context(), ready); err == nil {
		t.Error("the second accept of work that was ready took the spec too")
	}

	if err := r.Drop(t.Context(), ready); err == nil || !r.has(id) {
		t.Errorf("a job that landed since the developer saw it was dropped (%v)", err)
	}

	put(t, r.Top, spec, "# Checkout, as the developer changes it\n")
	if err := r.Accept(t.Context(), now()); err == nil {
		t.Error("the spec was retired over a change of the developer")
	}

	run(t, r.Top, "checkout", "--quiet", "--", spec)
	before, err := r.tip(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if err := r.Accept(t.Context(), now()); err != nil {
		t.Fatal(err)
	}

	if _, err := r.show(t.Context(), spec); err == nil {
		t.Error("main still holds the spec")
	}

	if n, err := git(t.Context(), r.Top, "rev-list", "--count", before+".."+trunkRef); err != nil || n != "1" {
		t.Errorf("the spec was retired in %s commits (%v)", n, err)
	}

	if _, err := os.Stat(r.Tree(id)); err == nil {
		t.Error("the worktree of the accepted job is still there")
	}
}

// TestBuild checks that kiln build commits the spec, and nothing else that the developer has staged. The session runs
// at the effort of its agent. Once the developer changes the spec, the next build tells the same session of it.
func TestBuild(t *testing.T) {
	r, _ := shop(t, Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{pluginDir + "/agents/builder.md": "---\neffort: high\n---\nBuild it.\n"})
	log := fakeRex(t, `case "$1" in session|send) exit 3 ;; run|new) echo '{"block_ids":["block:2"]}' ;; esac`)
	spec := specs + "/checkout.md"
	put(t, r.Top, "mine.go", "package mine\n")
	run(t, r.Top, "add", "mine.go")
	for _, c := range []struct{ text, told string }{
		{"# Checkout", "KILN_EFFORT=high"},
		{"# Checkout, as the developer changed it", "The developer changed the spec"},
	} {
		put(t, r.Top, spec, c.text+"\n")
		if ran, err := os.ReadFile(log); strings.Contains(string(ran), c.told) {
			t.Fatalf("before the build of %q, Rex has run (%v):\n%s", c.text, err, ran)
		}

		if _, err := r.Build(t.Context(), "checkout"); err != nil {
			t.Fatal(err)
		}

		if got, err := r.show(t.Context(), spec); err != nil || got != c.text {
			t.Errorf("main holds the spec as %q (%v), want %q", got, err, c.text)
		}

		if ran, err := os.ReadFile(log); err != nil || !strings.Contains(string(ran), c.told) {
			t.Errorf("the build of %q ran this in Rex (%v), want %q in it:\n%s", c.text, err, c.told, ran)
		}
	}

	if _, err := r.show(t.Context(), "mine.go"); err == nil {
		t.Error("main holds what the developer had only staged")
	}

	if _, err := r.Build(t.Context(), "checkout"); err == nil {
		t.Error("a build of a spec that did not change starts a second session")
	}
}

// TestDoneIsLeftAlone checks that a monitor does not start a session again on what a session found nothing to do for.
func TestDoneIsLeftAlone(t *testing.T) {
	r, job := repoWithJob(t)
	if err := r.Done(t.Context(), job, "it works as meant"); err != nil {
		t.Fatal(err)
	}

	b, err := r.read()
	if err != nil {
		t.Fatal(err)
	}

	if j := b.Jobs[job]; j.State != Done || j.Said != "it works as meant" {
		t.Errorf("the job is %s and says %q, want it done with its reason", j.State, j.Said)
	}

	if left := b.watch("bugs").Dropped; !slices.Contains(left, "bugs/gone.md") {
		t.Errorf("the monitor leaves %q alone, want bugs/gone.md among them", left)
	}

	if _, err := r.show(t.Context(), "bugs/gone.md"); err == nil {
		t.Error("main still holds the report that needs no fix")
	}
}

// TestDoneKeepsWork checks that a session cannot end its job as done while its worktree holds work. A report that it
// deleted would then stay on main, and the monitor would find it again.
func TestDoneKeepsWork(t *testing.T) {
	r, job := repoWithJob(t)
	report := filepath.Join(r.Tree(job), "bugs", "gone.md")
	if err := os.Remove(report); err != nil {
		t.Fatal(err)
	}

	if err := r.Done(t.Context(), job, "gone already"); err == nil {
		t.Error("Done took a job whose worktree holds a deleted report")
	}

	run(t, r.Tree(job), "commit", "--quiet", "--all", "-m", "docs: delete the report")
	if err := r.Done(t.Context(), job, "gone already"); err == nil {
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
		j := Job{Prompt: "Fix it.", Session: c.session}
		if got := j.first(c.words); got != c.want {
			t.Errorf("the session %q, opened with %q, is told %q, want %q", c.session, c.words, got, c.want)
		}
	}
}

// TestHold checks that work waits for the developer where it changes kiln's settings or a spec, except for a build that
// changes its own.
func TestHold(t *testing.T) {
	t.Parallel()
	build, fix := Job{From: "checkout", Spec: true}, Job{From: "bugs"}
	for _, c := range []struct {
		name  string
		job   Job
		file  string
		waits bool
	}{
		{"a build's own spec", build, specs + "/checkout.md", false},
		{"another spec", build, specs + "/refunds.md", true},
		{"a spec that a fix changes", fix, specs + "/checkout.md", true},
		{"the gate", build, ".kiln/kiln.json", true},
		{"a monitor", fix, monitors + "/bugs.md", true},
		{"Claude Code's settings", fix, ".claude/settings.json", true},
		{"code", fix, "internal/checkout/pay.go", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := repoWithJob(t)
			c.job.ID = id
			tree := r.Tree(id)
			if err := os.MkdirAll(filepath.Dir(filepath.Join(tree, c.file)), 0o755); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(tree, c.file), []byte("changed\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			run(t, tree, "add", "--all", "--force")
			run(t, tree, "commit", "--quiet", "-m", "feat: change a file")
			why, err := r.hold(t.Context(), &c.job, Monitor{}, "HEAD")
			if err != nil {
				t.Fatal(err)
			}

			if (why != "") != c.waits {
				t.Errorf("hold says %q, want work that waits: %t", why, c.waits)
			}

			if c.waits && !strings.Contains(why, "`"+c.file+"`") {
				t.Errorf("hold says %q, want %s quoted in it", why, c.file)
			}
		})
	}
}

// TestReview checks that a session is asked for the review that kiln.json names, and that kiln knows it once it ran.
func TestReview(t *testing.T) {
	c := Config{Review: "/code-review medium"}
	build, fix := Job{From: "checkout", Spec: true}, Job{From: "bugs"}
	got, want := askReview(c, "abc", fix), "`code-review` on it with the args `medium abc...HEAD`."
	if !strings.Contains(got, want) {
		t.Errorf("a fix is told %q, want %q in it", got, want)
	}

	if got, want := askReview(c, "abc", build), specs+"/checkout.md"; !strings.Contains(got, want) {
		t.Errorf("a build is told %q, want its spec %s in it", got, want)
	}

	for _, c2 := range []struct {
		tool, skill string
		reviewed    bool
	}{{"Skill", "code-review", true}, {"Skill", "simplify", false}, {"Bash", "", false}} {
		e := hookEvent{Name: "PostToolUse", Tool: c2.tool}
		e.Input.Skill = c2.skill
		job := new(Job)
		new(book).heard(job, e, c)
		if job.Reviewed != c2.reviewed {
			t.Errorf("after %s %s, reviewed is %t, want %t", c2.tool, c2.skill, job.Reviewed, c2.reviewed)
		}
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
			r, id := shop(t, Config{Gate: []string{"true"}}, "")
			err := r.update(t.Context(), func(b *book) error { b.Jobs[id].Block = "block:1"; return nil })
			if err != nil {
				t.Fatal(err)
			}

			if err := os.Remove(filepath.Join(r.Tree(id), ".git")); err != nil {
				t.Fatal(err)
			}

			fakeRex(t, `case "$1" in session) `+c.inspect+` ;; run|new) echo '{"block_ids":["block:2"]}' ;; esac`)
			if err := r.revive(t.Context()); (err != nil) != (c.inspect == "exit 1") {
				t.Errorf("revive returns %v", err)
			}

			b, err := r.read()
			if err != nil {
				t.Fatal(err)
			}

			if opened := b.Jobs[id].Block == "block:2"; opened != c.opens {
				t.Errorf("a tab was opened: %t, want %t", opened, c.opens)
			}

			if c.opens && !r.has(id) {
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

		if err := r.update(t.Context(), func(b *book) error { b.Jobs[id].State = Landed; return nil }); err != nil {
			t.Fatal(err)
		}

		if err := r.Settle(t.Context()); err != nil {
			t.Fatal(err)
		}

		b, err := r.read()
		if err != nil {
			t.Fatal(err)
		}

		if j := b.Jobs[id]; (j != nil) != work || work && j.State != Stuck || r.has(id) != work {
			t.Errorf("with work left: %t, the job is %v, and its worktree is there: %t", work, j, r.has(id))
		}
	}
}

// TestSettleDoesNotWait checks that a lock of git's holds up no look of the board, which settles first. The job goes at
// a later look, once the lock is gone.
func TestSettleDoesNotWait(t *testing.T) {
	t.Parallel()
	r, id := repoWithJob(t)
	if err := r.update(t.Context(), func(b *book) error { b.Jobs[id].State = Landed; return nil }); err != nil {
		t.Fatal(err)
	}

	lock := filepath.Join(r.Top, ".git", ref(id)+".lock")
	put(t, r.Top, ".git/"+ref(id)+".lock", "")
	ctx, cancel := context.WithTimeout(t.Context(), lockTime/4)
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

	if b, err := r.read(); err != nil || b.Jobs[id] != nil {
		t.Errorf("with the lock gone, the job is still there: %v (%v)", b.Jobs[id], err)
	}
}

// repoWithJob makes a repository with one bug report, and a job of the monitor bugs at work on it.
func repoWithJob(t *testing.T) (r *Repo, job string) {
	t.Helper()
	top := t.TempDir()
	run(t, top, "init", "--quiet", "-b", trunk)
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

	job = "bugs-gone"
	run(t, top, "worktree", "add", "--quiet", "-b", "kiln/"+job, r.Tree(job), trunk)
	err = r.update(t.Context(), func(b *book) error {
		b.Jobs[job] = &Job{ID: job, From: "bugs", Item: "bugs/gone.md", State: Working}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return r, job
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := git(t.Context(), dir, args...); err != nil {
		t.Fatal(err)
	}
}
