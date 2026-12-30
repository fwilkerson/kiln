package kiln

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/monitor"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestAlikeItemsEachGetAJob checks that a look starts on each item it finds, though two of them make the same name.
func TestAlikeItemsEachGetAJob(t *testing.T) {
	t.Parallel()
	r, _ := repoWithJob(t)
	config(t, r, settings.Config{Gate: []string{"true"}})
	playRex(t, r, `case "$1" in new | run) echo '{"block_ids":["block:new"]}' ;; esac`)

	m := settings.Monitor{Name: "lint", Check: "echo a.go; echo a/go", Sessions: 2, Lines: true}
	if now, err := r.look(t.Context(), m); err != nil {
		t.Fatalf("the look ends with %v, and the board shows %s: %s", err, now.What, now.Note)
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	for id, item := range map[string]string{"lint-a-go": "a.go", "lint-a-go-2": "a/go"} {
		if j, _ := b.Facts(id); j == nil || j.Item != item {
			t.Errorf("no job %s works on %s", id, item)
		}
	}
}

// TestDoneDuringLook checks that a monitor leaves alone what a session found nothing to do for while its check ran.
func TestDoneDuringLook(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, "exit 1")

	wait, changed := during(t, func() error { return r.Done(t.Context(), id, "it works as meant") })
	m := settings.Monitor{Name: "bugs", Check: wait + "echo bugs/gone.md", Sessions: 1, Lines: true}
	if _, err := r.look(t.Context(), m); err != nil {
		t.Fatal(err)
	}

	if err := <-changed; err != nil {
		t.Fatal(err)
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if left := b.Watch("bugs").Dropped; !slices.Contains(left, "bugs/gone.md") {
		t.Errorf("the monitor leaves %q alone, want bugs/gone.md among them", left)
	}
}

// TestJobNames checks that a job's name tells what it works on, also from what jobs that are long over worked on.
func TestJobNames(t *testing.T) {
	for _, c := range []struct{ monitor, item, want string }{
		{"bugs", "bugs/a-refund-is-lost.md", "bugs-a-refund-is-lost"},
		{"bugs", "bugs/größe.md", "bugs-gr-e"},
		{"deps-go", "charm.land/bubbletea/v2", "deps-go-charm-land-bubbletea-v2"},
		{"deps-go", "gopkg.in/yaml.v3", "deps-go-gopkg-in-yaml-v3"},
		{"lint", "internal/board/keys.go", "lint-internal-board-keys-go"},
		{"todos", "shop/cart.go: // TODO: round the discount down, as the shop's terms say, and test it with a refund",
			"todos-shop-cart-go-todo-d-test-it-with-a-refund"},
	} {
		m := settings.Monitor{Name: c.monitor, Lines: true}
		if got := taskFor(m, c.item, func(string) bool { return false }).ID; got != c.want {
			t.Errorf("the job of %s on %q is named %s, want %s", c.monitor, c.item, got, c.want)
		}
	}
}

// TestLandingDuringLook checks that a job whose work began to land while the monitor's check ran is not taken for one
// that stopped. Its session is idle, and has more to do where the gate refuses the work.
func TestLandingDuringLook(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, "[ \"$1\" != all ] || echo '"+tabThat(`"state":"idle",`+stamped(time.Hour))+"'")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block = "block:1" })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	wait, changed := during(t, func() error {
		return r.book.Update(t.Context(), func(b *book.Book) error {
			jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Lands = "its commit" })
			return nil
		})
	})

	m := settings.Monitor{Name: "bugs", Check: wait + "echo other", Sessions: 1, Lines: true}

	now, err := r.look(t.Context(), m)
	if err := errors.Join(err, <-changed); err != nil || !now.More {
		t.Errorf("the look is %+v (%v), want it to leave the work for later", now, err)
	}
}

// TestLookAfterAKill checks that a monitor looks again whatever state a killed kiln or check left its checkout in, and
// leaves the developer's own checkout alone.
func TestLookAfterAKill(t *testing.T) {
	t.Parallel()

	for name, kill := range map[string]func(t *testing.T, r *Repo){
		"a lock of git": func(t *testing.T, r *Repo) {
			t.Helper()

			dir, err := tryGit(t.Context(), r.Tree(".main"), "rev-parse", "--absolute-git-dir")
			if err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(dir, "index.lock"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"half a checkout": func(t *testing.T, r *Repo) {
			t.Helper()

			if err := os.Remove(filepath.Join(r.Tree(".main"), ".git")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
			m := settings.Monitor{Name: "lint", Check: "test -e bugs/gone.md", Sessions: 1}
			if _, err := r.look(t.Context(), m); err != nil {
				t.Fatal(err)
			}

			kill(t, r)
			put(t, r.Top, "bugs/gone.md", "mine\n")

			if now, err := r.look(t.Context(), m); err != nil || now.What != book.Healthy {
				t.Errorf("the next look is %s: %v", now.What, err)
			}

			if text, err := os.ReadFile(filepath.Join(r.Top, "bugs/gone.md")); err != nil || string(text) != "mine\n" {
				t.Errorf("the look undid a change of the developer: %q (%v)", text, err)
			}
		})
	}
}

// TestLookCutOff checks that a look which was cut off does not count, so that the next tick looks again.
func TestLookCutOff(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")

	ctx, cancel := context.WithCancel(t.Context())
	wait, _ := during(t, func() error { cancel(); return nil })
	if _, err := r.look(ctx, settings.Monitor{Name: "lint", Check: wait + "sleep 30", Sessions: 1}); err == nil {
		t.Error("the look that was cut off gives no error")
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if last := b.Watch("lint"); !last.At.IsZero() {
		t.Errorf("the look that was cut off counts as %s: %s", last.What, last.Note)
	}
}

// TestLookCutOffAtAStart checks that the book has a look which was cut off as it started a session. The next tick then
// goes on with what is left.
func TestLookCutOffAtAStart(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	ctx, cancel := context.WithCancel(t.Context())
	wait, _ := during(t, func() error { cancel(); return nil })
	playRex(t, r, wait+"exit 1")

	if _, err := r.look(ctx, settings.Monitor{Name: "lint", Check: "echo a.go", Sessions: 1}); err == nil {
		t.Error("the look that was cut off gives no error")
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if last := b.Watch("lint"); last.At.IsZero() || !last.More {
		t.Errorf("the book holds %+v, want the look, with more to do", last)
	}
}

// TestLookWithoutACheckout checks that the board gets the reason why a check could not even start.
func TestLookWithoutACheckout(t *testing.T) {
	t.Parallel()

	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	hook := filepath.Join(r.Top, ".git", "hooks", "post-checkout")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho no room >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := r.look(t.Context(), settings.Monitor{Name: "lint", Check: "true", Sessions: 1}); err == nil {
		t.Error("the look gives no error")
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	last := b.Watch("lint")
	if last.What != book.Broken || !strings.Contains(last.Note, "no room") {
		t.Errorf("the board shows %q: %q, want why the look failed", last.What, last.Note)
	}

	if !last.More {
		t.Error("the monitor waits for its next time, though its check never ran")
	}
}

// TestNext checks that the end of a job has its monitor look again only where work is left and the monitor is on.
func TestNext(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	for _, c := range []struct{ more, on bool }{{false, true}, {true, false}, {true, true}} {
		err := r.book.Update(t.Context(), func(b *book.Book) error {
			jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.State = job.Ready })
			*b.Watch("bugs") = book.Watch{More: c.more}
			b.On["bugs"] = c.on

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		if err := r.lookForRest(t.Context(), "bugs"); err != nil {
			t.Fatal(err)
		}

		b, err := r.book.Read()
		if err != nil {
			t.Fatal(err)
		}

		if looked := !b.Watch("bugs").At.IsZero(); looked != (c.more && c.on) {
			t.Errorf("with work left: %t, and on: %t, the monitor looked: %t", c.more, c.on, looked)
		}
	}
}

// TestNoCheckLooksAgain checks that a monitor with no check starts a session again after one that found nothing to do.
func TestNoCheckLooksAgain(t *testing.T) {
	t.Parallel()

	for _, m := range []settings.Monitor{{Name: "tidy", Sessions: 1}, {Name: "tidy", Sessions: 1, Lines: true}} {
		r, id := repoWithJob(t)

		items, err := monitor.Check(t.Context(), m, r.Top, "")
		if err != nil {
			t.Fatal(err)
		}

		task := taskFor(m, items[0], func(string) bool { return false })
		task.ID = id

		if err := r.book.Update(t.Context(), func(b *book.Book) error { b.Add(job.New(task, nil)); return nil }); err != nil {
			t.Fatal(err)
		}

		if err := r.Done(t.Context(), id, "nothing to tidy"); err != nil {
			t.Fatal(err)
		}

		b, err := r.book.Read()
		if err != nil {
			t.Fatal(err)
		}

		// The job is over, and gone from the book by the next look.
		left := b.Watch(m.Name).Dropped
		if next, _ := monitor.Pick(m, items, left, nil); len(next) != 1 {
			t.Errorf("with lines %t, the next look starts %d sessions, want 1. The monitor leaves %q alone", m.Lines,
				len(next), left)
		}
	}
}

// TestRunOneCountsForSince checks that a monitor whose check looks only at what is new leaves a named find alone once
// its job is over. Until KILN_SINCE moves, the check still finds it.
func TestRunOneCountsForSince(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, opensTabs)
	commit(t, r.Top, map[string]string{settings.Monitors + "/lint.md": "---\ncheck: echo a.go ${KILN_SINCE:+since}\n" +
		"each: line\n---\nFix {{found}}.\n"})

	j, err := r.RunOne(t.Context(), "lint", "a.go", "", Order{})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.book.Update(t.Context(), func(b *book.Book) error { b.Remove(j.ID); return nil }); err != nil {
		t.Fatal(err)
	}

	m, err := settings.ReadMonitor(t.Context(), r.git, "lint")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := r.look(t.Context(), m); err != nil {
		t.Fatal(err)
	}

	if got := jobIDs(t, r); !slices.Equal(got, []string{id}) {
		t.Errorf("after the look, the jobs are %q, want no second one on a.go", got)
	}
}

// TestRunOneKeepsADrop checks that a monitor leaves alone what the developer dropped while the tab of its job opened.
func TestRunOneKeepsADrop(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{settings.Monitors + "/bugs.md": bugsMonitor, "bugs/a.md": "# A\n"})

	wait, dropped := during(t, func() error {
		return r.book.Update(t.Context(), func(b *book.Book) error {
			j := jobIn(t, b, "bugs-a")
			j.Drop()
			b.DropItem(j.Facts())

			return nil
		})
	})
	playRex(t, r, `case "$1" in new | run) `+wait+`echo '{"block_ids":["block:new"]}' ;; esac`)

	if _, err := r.RunOne(t.Context(), "bugs", "bugs/a.md", "", Order{}); err != nil {
		t.Fatal(err)
	}

	if err := <-dropped; err != nil {
		t.Fatal(err)
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if left := b.Watch("bugs").Dropped; !slices.Equal(left, []string{"bugs/a.md"}) {
		t.Errorf("the monitor leaves %q alone, want bugs/a.md", left)
	}
}

// TestRunOneRefuses checks that nothing starts on what is not there to name, or has a job, and that the developer hears
// why.
func TestRunOneRefuses(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, opensTabs)
	commit(t, r.Top, map[string]string{
		settings.Monitors + "/bugs.md": bugsMonitor,
		settings.Monitors + "/hunt.md": "---\ncheck: echo all\n---\nHunt.\n",
	})
	put(t, r.Top, "bugs/new.md", "# Not committed\n")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.State = job.Ready })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ monitor, find, want string }{
		{"bugs", "bugs/gone.md", id + ", which is ready"},
		{"bugs", "bugs/new.md", "not committed"},
		{"hunt", "all", "nothing to name"},
	} {
		if _, err := r.RunOne(t.Context(), c.monitor, c.find, "", Order{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("naming %s of %s gives %v, want %q in it", c.find, c.monitor, err, c.want)
		}
	}

	if got := jobIDs(t, r); !slices.Equal(got, []string{id}) {
		t.Errorf("the jobs are %q, want none but the first", got)
	}
}

// TestRunOneStartsOnlyThat checks that a named report gets its session beside as many as may work, though its last job
// was dropped. The monitor stays as it was, and starts nothing more once it looks. The session hears the words also
// where its tab closed before it began.
func TestRunOneStartsOnlyThat(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	log := playRex(t, r, opensTabs)
	commit(t, r.Top, map[string]string{settings.Monitors + "/bugs.md": bugsMonitor,
		"bugs/a.md": "# A\n", "bugs/b.md": "# B\n", "bugs/c.md": "# C\n"})

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		b.Watch("bugs").Dropped = []string{"bugs/a.md", "bugs/c.md"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	const words = "Leave the counter to ready-ticket."

	j, err := r.RunOne(t.Context(), "bugs", "bugs/c.md", words, Order{})
	if err != nil {
		t.Fatal(err)
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if w := b.Watch("bugs"); b.On["bugs"] || !w.At.IsZero() || !slices.Equal(w.Dropped, []string{"bugs/a.md"}) {
		t.Errorf("the monitor is on: %t, and holds %+v, want it off, with no look, and only bugs/a.md dropped",
			b.On["bugs"], w)
	}

	if err := r.open(t.Context(), j, cutOff); err != nil {
		t.Fatal(err)
	}

	if ran, err := os.ReadFile(log); err != nil || strings.Count(string(ran), words) != 2 {
		t.Errorf("Rex has run this (%v), want the words as the tab opens, and as it opens again:\n%s", err, ran)
	}

	m, err := settings.ReadMonitor(t.Context(), r.git, "bugs")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := r.look(t.Context(), m); err != nil {
		t.Fatal(err)
	}

	if got := jobIDs(t, r); !slices.Equal(got, []string{"bugs-c", id}) {
		t.Errorf("the jobs are %q, want one for bugs/c.md beside the first", got)
	}
}

// TestRunSaysWhatItWaitsFor checks that the developer learns which look holds up theirs, also where kiln tick is at it.
func TestRunSaysWhatItWaitsFor(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	theirs := opened(t, r.Top)

	var said []string

	wait, heard := during(t, func() error {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		theirs.Waits = func(what string) {
			said = append(said, what)

			cancel()
		}

		if _, err := theirs.Run(ctx, "bugs"); ctx.Err() == nil {
			return fmt.Errorf("the look of bugs did not wait (%w)", err)
		}

		return nil
	})

	commit(t, r.Top, map[string]string{settings.Monitors + "/hunt.md": "---\ncheck: " + wait + "\n---\nHunt.\n"})

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		b.Remove(id)
		b.On["hunt"] = true

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := errors.Join(r.Tick(t.Context()), <-heard); err != nil {
		t.Fatal(err)
	}

	const want = "the look of bugs waits for the look of hunt, which began at "
	if len(said) != 1 || !strings.HasPrefix(said[0], want) {
		t.Errorf("the developer hears %q, want %q once", said, want)
	}
}

// TestSinceWaitsForASession checks that KILN_SINCE stays where it is until sessions were told all that a look found.
func TestSinceWaitsForASession(t *testing.T) {
	t.Parallel()

	const commits = "git log --reverse --format=%s $KILN_SINCE..HEAD"

	for _, c := range []struct {
		name string
		m    settings.Monitor
		// busy is whether a session is at work, and item what it was told.
		busy bool
		item string
		told []string
		want []string // what the next look finds
	}{
		{"a session at work", settings.Monitor{Sessions: 1}, true, "older", nil, []string{"one\ntwo\nthree"}},
		{"a session that cannot start", settings.Monitor{Sessions: 1}, false, "", nil, []string{"one\ntwo\nthree"}},
		{"a line too many", settings.Monitor{Sessions: 1, Lines: true}, true, "one", nil, []string{"one", "two", "three"}},
		{"each line told", settings.Monitor{Sessions: 1, Lines: true}, true, "two", []string{"one"}, []string{"three"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := repoWithJob(t)
			playRex(t, r, "") // which has no tab
			config(t, r, settings.Config{Gate: []string{"true"}})
			mustGit(t, r.Top, "branch", "kiln/bugs/taken") // git then has no place for the branch kiln/bugs of a session

			since, err := r.git.MainTip(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			err = r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Item, j.Changed = c.item, time.Now() })

				if !c.busy {
					b.Remove(id)
				}

				*b.Watch("bugs") = book.Watch{At: time.Now(), Tip: since, Told: c.told}

				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			c.m.Name, c.m.Check = "bugs", commits

			for _, subject := range []string{"one", "two"} {
				mustGit(t, r.Top, "commit", "--quiet", "--allow-empty", "-m", subject)
			}

			now, err := r.look(t.Context(), c.m)
			if (err == nil) != c.busy || (now.What == book.Broken) == c.busy {
				t.Fatalf("the look ends with %v, and the board shows %s: %s", err, now.What, now.Note)
			}

			mustGit(t, r.Top, "commit", "--quiet", "--allow-empty", "-m", "three")

			b, err := r.book.Read()
			if err != nil {
				t.Fatal(err)
			}

			items, err := monitor.Check(t.Context(), c.m, r.Top, b.Watch("bugs").Tip)
			if err != nil || !slices.Equal(items, c.want) {
				t.Errorf("the next look finds %q (%v), want %q", items, err, c.want)
			}
		})
	}
}

// TestWaitingHoldsUpNoOther checks that a monitor goes on with other work while a session of it waits for the
// developer, which may take all night. Where Rex does not answer, the session may be at work.
func TestWaitingHoldsUpNoOther(t *testing.T) {
	t.Parallel()

	m := settings.Monitor{Name: "bugs", Sessions: 1, Lines: true}
	says := func(state string, ago time.Duration) string {
		return "echo '" + tabThat(`"state":"`+state+`",`+stamped(ago)) + "'"
	}

	for _, c := range []struct {
		name, rex string
		want      int
	}{
		{"asks", says(rex.Blocked, time.Hour), 1},
		{"stopped", says(rex.Idle, time.Hour), 1},
		{"is at work", says(rex.Working, time.Hour), 0},
		{"is between two turns", says(rex.Idle, justNow), 0},
		{"Rex says nothing of", "exit 1", 0},
	} {
		r := &Repo{book: book.New(t.TempDir(), nil)}
		playRex(t, r, c.rex)

		err := r.book.Update(t.Context(), func(b *book.Book) error {
			b.Add(jobtest.New(t, job.Facts{ID: "bugs-a", From: "bugs", Item: "a.md", State: job.Working, Block: "block:1"}))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		jobs, _, err := r.jobs(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		if next, _ := monitor.Pick(m, []string{"a.md", "b.md"}, nil, jobsOf(m.Name, jobs)); len(next) != c.want {
			t.Errorf("beside a session that %s, the monitor starts on %q, want %d", c.name, next, c.want)
		}
	}
}

const (
	// bugsMonitor lets one session work at a time.
	bugsMonitor = "---\ncheck: git ls-files 'bugs/*.md'\neach: line\n---\nFix {{found}}.\n"
	// opensTabs plays a Rex that opens each tab, and says of none that it is open.
	opensTabs = `case "$1" in new | run) echo '{"block_ids":["block:new"]}' ;; esac`
)

// during returns the start of a check that waits until change ran, and what change returned.
func during(t *testing.T, change func() error) (check string, changed <-chan error) {
	t.Helper()
	dir, result := t.TempDir(), make(chan error, 1)
	running, goOn := filepath.Join(dir, "running"), filepath.Join(dir, "go-on")
	ctx, cancel := await.Context(t)

	go func() {
		defer cancel()

		for ctx.Err() == nil {
			if _, err := os.Stat(running); err == nil {
				err := change()
				result <- err

				_ = os.WriteFile(goOn, nil, 0o600)

				return
			}

			time.Sleep(10 * time.Millisecond)
		}

		result <- ctx.Err()
	}()

	return "touch '" + running + "'; until [ -e '" + goOn + "' ]; do sleep 0.01; done; ", result
}

// jobIDs names the jobs that there are.
func jobIDs(t *testing.T, r *Repo) []string {
	t.Helper()

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for _, j := range b.Jobs() {
		ids = append(ids, j.ID)
	}

	return ids
}
