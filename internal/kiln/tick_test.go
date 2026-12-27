package kiln

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
)

// TestAskingHoldsUpNoOther checks that a monitor goes on with other work while a session of it asks the developer
// something, which may take all night.
func TestAskingHoldsUpNoOther(t *testing.T) {
	m := Monitor{Name: "bugs", Sessions: 1, Lines: true}
	for state, want := range map[string]int{rex.Blocked: 1, rex.Working: 0} {
		fakeRex(t, `echo '[{"block":"block:1","records":[{"app":"claude-code","state":"`+state+`"}]}]'`)
		jobs := map[string]*Job{"bugs-a": {From: "bugs", Item: "a.md", State: Working, Block: "block:1"}}
		asking(t.Context(), m, jobs)
		if next, _ := m.pick([]string{"a.md", "b.md"}, nil, jobs); len(next) != want {
			t.Errorf("beside a session that is %s, the monitor starts on %q, want %d", state, next, want)
		}
	}
}

// TestDoneDuringLook checks that a monitor leaves alone what a session found nothing to do for while its check ran.
func TestDoneDuringLook(t *testing.T) {
	r, job := shop(t, Config{Gate: []string{"true"}}, "")
	fakeRex(t, "exit 1")
	wait, changed := during(t, func() error { return r.Done(t.Context(), job, "it works as meant") })
	m := Monitor{Name: "bugs", Check: wait + "echo bugs/gone.md", Sessions: 1, Lines: true}
	if _, err := r.look(t.Context(), m); err != nil {
		t.Fatal(err)
	}

	if err := <-changed; err != nil {
		t.Fatal(err)
	}

	b, err := r.read()
	if err != nil {
		t.Fatal(err)
	}

	if left := b.watch("bugs").Dropped; !slices.Contains(left, "bugs/gone.md") {
		t.Errorf("the monitor leaves %q alone, want bugs/gone.md among them", left)
	}
}

// TestJobNames checks that a job's name tells what it works on, also from what jobs that are long over worked on.
func TestJobNames(t *testing.T) {
	for _, c := range []struct{ monitor, item, want string }{
		{"bugs", "bugs/a-refund-is-lost.md", "bugs-a-refund-is-lost"},
		{"deps-go", "charm.land/bubbletea/v2", "deps-go-charm-land-bubbletea-v2"},
		{"deps-go", "gopkg.in/yaml.v3", "deps-go-gopkg-in-yaml-v3"},
		{"lint", "internal/board/keys.go", "lint-internal-board-keys-go"},
		{"todos", "shop/cart.go: // TODO: round the discount down, as the shop's terms say, and test it with a refund",
			"todos-shop-cart-go-todo-round-the-d-say-and-test-it-with-a-refund"},
	} {
		m := Monitor{Name: c.monitor, Lines: true}
		if got := m.job(c.item, map[string]*Job{}).ID; got != c.want {
			t.Errorf("the job of %s on %q is named %s, want %s", c.monitor, c.item, got, c.want)
		}
	}
}

// TestNext checks that the end of a job has its monitor look again only where work is left. The developer may have the
// monitors off.
func TestNext(t *testing.T) {
	t.Parallel()
	r, job := shop(t, Config{Gate: []string{"true"}}, "")
	for _, more := range []bool{false, true} {
		err := r.update(t.Context(), func(b *book) error {
			b.Jobs[job].State = Ready
			b.Monitors["bugs"] = &Watch{More: more}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		if err := r.next(t.Context(), "bugs"); err != nil {
			t.Fatal(err)
		}

		b, err := r.read()
		if err != nil {
			t.Fatal(err)
		}

		if looked := !b.Monitors["bugs"].At.IsZero(); looked != more {
			t.Errorf("with work left: %t, the monitor looked: %t", more, looked)
		}
	}
}

// TestNoCheckLooksAgain checks that a monitor with no check starts a session again after one that found nothing to do.
func TestNoCheckLooksAgain(t *testing.T) {
	for _, m := range []Monitor{{Name: "tidy", Sessions: 1}, {Name: "tidy", Sessions: 1, Lines: true}} {
		r, id := repoWithJob(t)
		items, err := m.look(t.Context(), r.Top, "")
		if err != nil {
			t.Fatal(err)
		}

		job := m.job(items[0], map[string]*Job{})
		job.ID = id
		if err := r.update(t.Context(), func(b *book) error { b.Jobs[id] = &job; return nil }); err != nil {
			t.Fatal(err)
		}

		if err := r.Done(t.Context(), id, "nothing to tidy"); err != nil {
			t.Fatal(err)
		}

		b, err := r.read()
		if err != nil {
			t.Fatal(err)
		}

		// The job is over, and gone from the book by the next look.
		left := b.watch(m.Name).Dropped
		if next, _ := m.pick(items, left, map[string]*Job{}); len(next) != 1 {
			t.Errorf("with lines %t, the next look starts %d sessions, want 1. The monitor leaves %q alone", m.Lines,
				len(next), left)
		}
	}
}

// TestOffDuringTick checks that a monitor does not look once the developer turned it off, though the check of another
// ran at the time.
func TestOffDuringTick(t *testing.T) {
	r, job := repoWithJob(t)
	config(t, r, Config{Gate: []string{"true"}})
	if err := r.update(t.Context(), func(b *book) error { delete(b.Jobs, job); return nil }); err != nil {
		t.Fatal(err)
	}

	wait, changed := during(t, func() error { return r.Off(t.Context(), "second") })
	for name, check := range map[string]string{"first": wait, "second": "true"} {
		file := filepath.Join(r.Top, monitors, name+".md")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(file, []byte("---\ncheck: "+check+"\n---\nFix it.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	run(t, r.Top, "add", "--all", monitors)
	run(t, r.Top, "commit", "--quiet", "-m", "chore: add monitors")
	if err := r.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := <-changed; err != nil {
		t.Fatal(err)
	}

	b, err := r.read()
	if err != nil {
		t.Fatal(err)
	}

	if at := b.watch("second").At; !at.IsZero() {
		t.Errorf("the monitor looked at %s, after it was turned off", at)
	}
}

// TestSinceWaitsForASession checks that KILN_SINCE stays where it is until sessions were told all that a look found.
func TestSinceWaitsForASession(t *testing.T) {
	t.Parallel()
	const commits = "git log --reverse --format=%s $KILN_SINCE..HEAD"
	for _, c := range []struct {
		name string
		m    Monitor
		// busy is whether a session is at work, and item what it was told.
		busy bool
		item string
		told []string
		want []string // what the next look finds
	}{
		{"a session at work", Monitor{Sessions: 1}, true, "older", nil, []string{"one\ntwo\nthree"}},
		{"a session that cannot start", Monitor{Sessions: 1}, false, "", nil, []string{"one\ntwo\nthree"}},
		{"a line too many", Monitor{Sessions: 1, Lines: true}, true, "one", nil, []string{"one", "two", "three"}},
		{"each line told", Monitor{Sessions: 1, Lines: true}, true, "two", []string{"one"}, []string{"three"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, job := repoWithJob(t)
			config(t, r, Config{Gate: []string{"true"}})
			run(t, r.Top, "branch", "kiln/bugs/taken") // git then has no place for the branch kiln/bugs of a session
			since, err := r.tip(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			err = r.update(t.Context(), func(b *book) error {
				b.Jobs[job].Item = c.item
				if !c.busy {
					delete(b.Jobs, job)
				}

				b.Monitors["bugs"] = &Watch{At: time.Now(), Tip: since, Told: c.told}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			c.m.Name, c.m.Check = "bugs", commits
			for _, subject := range []string{"one", "two"} {
				run(t, r.Top, "commit", "--quiet", "--allow-empty", "-m", subject)
			}

			if _, err := r.look(t.Context(), c.m); (err == nil) != c.busy {
				t.Fatalf("the look ends with %v", err)
			}

			run(t, r.Top, "commit", "--quiet", "--allow-empty", "-m", "three")
			b, err := r.read()
			if err != nil {
				t.Fatal(err)
			}

			items, err := c.m.look(t.Context(), r.Top, b.watch("bugs").Tip)
			if err != nil || !slices.Equal(items, c.want) {
				t.Errorf("the next look finds %q (%v), want %q", items, err, c.want)
			}
		})
	}
}

// during returns the start of a check that waits until change ran, and what change returned.
func during(t *testing.T, change func() error) (check string, changed <-chan error) {
	t.Helper()
	dir, result := t.TempDir(), make(chan error, 1)
	running, goOn := filepath.Join(dir, "running"), filepath.Join(dir, "go-on")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	go func() {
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
