package board

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// TestADiffIsReadOnce checks that git does not start each second for a diff that stays open. Once the job changed, the
// board reads the diff again, since that is what the developer accepts.
func TestADiffIsReadOnce(t *testing.T) {
	t.Parallel()

	one := kiln.JobNow{ID: "checkout", State: job.Ready, Changed: time.Unix(1, 0)}
	m := newModel(t.Context(), nil)
	next, _ := m.showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{one}}})

	m = next.(model).turn(diffSheet)
	next, _ = m.Update(detailed{of: m.rows[0], sheet: diffSheet, diff: &diff{w: m.w - 1}})
	if next, _ = next.Update(again{}); next.(model).reading {
		t.Error("the board reads the same diff again")
	}

	one.Changed = time.Unix(2, 0)

	next, _ = next.(model).showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{one}}})
	if next, _ = next.Update(again{}); !next.(model).reading {
		t.Error("the board goes on to show the diff of a job that changed")
	}
}

// TestAJobThatIsBackIsNotDroppedUnseen checks that x waits for the text of a job that was over and went back to work.
// Until then the screen shows the tab that stood in for the job, since the person has words for it.
func TestAJobThatIsBackIsNotDroppedUnseen(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	one := kiln.JobNow{Open: true, ID: "alpha", Block: "alpha", State: job.Working}
	look := func(jobs ...kiln.JobNow) {
		next, _ := d.showLook(looked{now: kiln.Now{Jobs: jobs, Open: []string{"alpha"}}})
		d.model = next.(model)
	}

	look(one)

	for _, key := range []string{"m", "y", "esc"} {
		d.press(key)
	}

	look()
	d.read()
	look(one)
	d.press("x")

	if d.sure != nil || !strings.Contains(d.line, "not on the screen yet") {
		t.Errorf("x does not wait for the text of the job: %q", d.line)
	}

	d.read()
	d.press("x")

	if d.sure == nil {
		t.Error("x does nothing once the text is there")
	}
}

// TestAKeyActsOnTheRowThatTookThePlace checks that the first key goes to the row that the developer sees selected, once
// they had the time to see it. They may have sent the row before it away themselves.
func TestAKeyActsOnTheRowThatTookThePlace(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		for key, want := range map[string]string{"enter": "focus beta", "1": "press beta 1", "m": "say beta x"} {
			d := newDesk(t, asks("alpha", "a"), atWork("beta"))
			beta := atWork("beta")
			if key == "1" {
				beta = asks("beta", "b")
			}

			d.look(beta)
			d.read()
			d.pause()

			next, do := d.Update(tea.KeyPressMsg(keyOf(key)))
			d.model = next.(model)
			if key == "m" {
				d.press("x")
				next, do = d.Update(tea.KeyPressMsg(keyOf("enter")))
				d.model = next.(model)
			}

			if do == nil {
				t.Errorf("%s does nothing: %q", key, d.line)
				continue
			}

			do()

			if !slices.Equal(*d.calls, []string{want}) {
				t.Errorf("%s asks for %q, want %q", key, *d.calls, want)
			}
		}
	})
}

// TestAKeyActsOnlyOnWhatIsShown checks that a key does nothing where the board changed under it. The selected row may
// have left, or its session may ask what its text does not show yet. The key would allow what nobody read.
func TestAKeyActsOnlyOnWhatIsShown(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := newDesk(t, asks("alpha", "approve Bash: ls"), asks("beta", "approve Bash: git push --force"))
		d.read()
		d.look(asks("beta", "approve Bash: git push --force"))

		for _, key := range []string{"1", "enter", "j", "q"} {
			next, do := d.Update(tea.KeyPressMsg(keyOf(key)))
			d.model = next.(model)
			if foot := ansi.Strip(d.foot()); do != nil || !strings.Contains(foot, "alpha just left the board") {
				t.Errorf("as alpha leaves, %s does something, or the foot does not say why not: %q", key, foot)
			}
		}

		next, _ := d.Update(tea.MouseClickMsg{X: 3, Y: headRows + 1})
		if d.model = next.(model); !strings.Contains(d.line, "alpha just left the board") {
			t.Errorf("as alpha leaves, a click on beta does something: %q", d.line)
		}

		d.pause()
		d.read()

		if d.press("1"); len(*d.calls) > 0 {
			t.Errorf("as the text of beta comes up, 1 asks for %q", *d.calls)
		}

		d.pause()
		d.press("1")

		if want := []string{"press beta 1"}; !slices.Equal(*d.calls, want) {
			t.Errorf("once beta was there to see, 1 asks for %q, want %q", *d.calls, want)
		}

		d.press("1")
		d.look(asks("beta", "approve Bash: rm -rf /"))
		d.press("1")

		if len(*d.calls) != 1 {
			t.Errorf("before the text of the next request is there, 1 asks for %q", (*d.calls)[1:])
		}

		d.read()
		d.press("1")

		if len(*d.calls) != 2 {
			t.Error("1 does not answer the request that the text shows")
		}
	})
}

// TestAPermissionTakesNoWords checks that no words go to a session that asks for a permission, where return could allow
// it, and that the developer keeps them. The foot names who gets them, since the rows move meanwhile.
func TestAPermissionTakesNoWords(t *testing.T) {
	t.Parallel()
	d := newDesk(t, asks("alpha", "approve Bash: ls"))
	works := kiln.TabNow{Block: "alpha", Name: "alpha", Live: rex.Status{State: rex.Working}}
	d.look(works)
	d.press("m")
	d.press("x")

	if foot := ansi.Strip(d.foot()); !strings.Contains(foot, "to alpha ›\n x") {
		t.Errorf("the foot reads %q, want who gets the words", foot)
	}

	d.look(asks("beta", "b"), asks("alpha", "approve Bash: ls"))
	d.press("enter")

	if text := ansi.Strip(d.draw()); len(*d.calls) > 0 || !strings.Contains(text, "to alpha ›\n x") ||
		!strings.Contains(text, "alpha asks for a permission") {
		t.Errorf("the words went to a permission as %q, or are lost, or nothing says why:\n%s", *d.calls, text)
	}

	d.press("esc")
	d.look(works)
	d.press("m")
	d.press("enter")

	if want := []string{"say alpha x"}; !slices.Equal(*d.calls, want) {
		t.Errorf("after the permission, return asks for %q, want %q", *d.calls, want)
	}
}

// TestAnotherSessionHoldsUpNoKey checks that a key answers a session while something is still on its way to another.
// What the foot says meanwhile stays once that arrives.
func TestAnotherSessionHoldsUpNoKey(t *testing.T) {
	t.Parallel()
	d := newDesk(t, asks("alpha", "a"), asks("beta", "b"))
	d.read()
	next, slow := d.Update(tea.KeyPressMsg{Text: "1"})
	next, _ = next.Update(tea.KeyPressMsg{Text: "1"})
	d.model = next.(model)

	refused := d.line
	next, _ = d.Update(slow())
	if d.model = next.(model); refused == "" || d.line != refused {
		t.Errorf("the foot reads %q once the first key arrived, want %q", d.line, refused)
	}

	d.read()
	next, slow = d.Update(tea.KeyPressMsg{Text: "1"})
	next, _ = next.Update(tea.KeyPressMsg{Text: "j"})
	d.model = next.(model)
	d.read()

	next, do := d.Update(tea.KeyPressMsg{Text: "1"})
	if do == nil {
		t.Fatalf("beta gets no key while one is on its way to alpha: %q", next.(model).line)
	}

	next, _ = next.Update(do())
	next, _ = next.Update(slow())
	if want := []string{"press alpha 1", "press beta 1", "press alpha 1"}; !slices.Equal(*d.calls, want) ||
		len(next.(model).sending) > 0 {
		t.Errorf("the keys ask for %q, want %q", *d.calls, want)
	}
}

// TestNoReadWhileAKeyIsOnItsWay checks that the board does not read a session's screen again and again until a key has
// arrived there.
func TestNoReadWhileAKeyIsOnItsWay(t *testing.T) {
	t.Parallel()
	d := newDesk(t, asks("alpha", "a"))
	d.read()

	m, read := d.readSelected()
	next, _ := m.Update(tea.KeyPressMsg{Text: "1"})
	if _, again := next.Update(read()); again != nil {
		t.Error("the board reads the screen again while the key is on its way")
	}
}

// TestThePastIsReadOnce checks that a board left open on something that landed does not have git show it each second.
// A read that failed is tried again.
func TestThePastIsReadOnce(t *testing.T) {
	t.Parallel()
	m := newModel(t.Context(), nil)
	landed := book.Event{What: string(job.Landed), Commits: []string{"abc"}}

	next, read := m.showLook(looked{now: kiln.Now{Log: []book.Event{landed}}})
	if m = next.(model); read == nil || !m.reading {
		t.Fatal("the board does not read what landed")
	}

	for _, failed := range []bool{true, false} {
		next, _ = m.Update(detailed{of: m.rows[0], text: "fix: keep the last page", failed: failed})
		next, _ = next.Update(again{})
		if next.(model).reading != failed {
			t.Errorf("after a read that failed: %t, the board reads it again: %t", failed, !failed)
		}
	}
}

// desk is a board under test, with the calls that reach its sessions.
type desk struct {
	model

	calls *[]string
}

func (d *desk) look(tabs ...kiln.TabNow) {
	next, _ := d.showLook(looked{now: kiln.Now{Tabs: tabs, Open: []string{"alpha", "beta"}}})
	d.model = next.(model)
}

// pause gives the developer the time to see what the board selected. A test that turns on this time runs in synctest,
// where no other time passes.
func (d *desk) pause() { time.Sleep(glance) }

// press presses a key, and has what it sends arrive.
func (d *desk) press(key string) {
	next, _ := d.Update(tea.KeyPressMsg(keyOf(key)))
	for d.model = next.(model); len(d.sending) > 0; d.model = next.(model) {
		next, _ = d.Update(d.sendNext(d.sending[0].to.key)())
	}
}

// read has the text of the selected row arrive.
func (d *desk) read() {
	d.reading = false // one that began before is not run here
	m, read := d.readSelected()
	next, _ := m.Update(read())
	d.model = next.(model)
}

// asks is a tab whose session asks for a permission.
func asks(name, what string) kiln.TabNow {
	return kiln.TabNow{Block: name, Name: name, Live: rex.Status{State: rex.Blocked, Kind: rex.Permission, Says: what}}
}

func keyOf(name string) tea.Key {
	switch name {
	case "enter":
		return tea.Key{Code: tea.KeyEnter}
	case "esc":
		return tea.Key{Code: tea.KeyEscape}
	case "space":
		return tea.Key{Code: tea.KeySpace, Text: " "}
	}

	return tea.Key{Text: name}
}

func newDesk(t *testing.T, tabs ...kiln.TabNow) *desk {
	var calls []string

	d := &desk{model: newModel(t.Context(), heard{calls: &calls}), calls: &calls}
	d.w, d.h = 100, 40
	d.look(tabs...)

	return d
}
