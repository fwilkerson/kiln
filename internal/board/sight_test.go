package board

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestALookThatHangsShows checks that the board says how old it is while a look does not end, and starts no other
// beside it. Once that one ended, another starts at once where something was done meanwhile.
func TestALookThatHangsShows(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"))
	next, _ := d.Update(again{})

	d.model = next.(model)
	d.seen = d.seen.Add(-20 * time.Second)
	if _, look := d.model.look(); look != nil {
		t.Error("a second look starts beside the one that hangs")
	}

	if text := ansi.Strip(d.draw()); !strings.Contains(text, "20s old") {
		t.Errorf("nothing says that the board is 20 seconds old:\n%s", text)
	}

	if s := d.status(); s.State != tea.ProgramStateError {
		t.Errorf("the board tells Rex %q, want an error", s.State)
	}

	next, _ = d.Update(did{what: "accepted beta"})
	d.model = next.(model)
	d.look(atWork("alpha"))

	if !d.looking {
		t.Error("no look follows at once, though the one that hung may have missed what was done")
	}

	d.look(atWork("alpha"))

	if d.looking {
		t.Error("a look has another one follow at once, though nothing was done")
	}
}

// TestNothingSeenIsNoEmptyProject checks that the board does not pass for that of an empty project before a look went
// well, and says why none does.
func TestNothingSeenIsNoEmptyProject(t *testing.T) {
	t.Parallel()
	m := newModel(t.Context(), nil)

	m.w, m.h = 100, 40
	next, _ := m.Update(looked{err: errors.New("rex is not there")})
	for _, m := range []model{m, next.(model)} {
		if text := ansi.Strip(m.draw()); strings.Contains(text, "Nothing here yet") ||
			strings.Contains(text, "monitors") || m.lost != nil && !strings.Contains(text, "rex is not there") {
			t.Errorf("after the error %v, the board shows:\n%s", m.lost, text)
		}
	}
}

// TestTroubleShowsWhileItLasts checks that the board says that it shows what it last knew, for as long as its looks
// fail. The foot goes on naming the keys.
func TestTroubleShowsWhileItLasts(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"))
	keys := ansi.Strip(d.foot())

	next, _ := d.Update(looked{err: errors.New("rex is lost")})
	d.model = next.(model)
	if text := ansi.Strip(d.draw()); !strings.Contains(text, "old: rex is lost") || !strings.Contains(text, "alpha") ||
		ansi.Strip(d.foot()) != keys {
		t.Errorf("after a look that failed, the board does not show why, what it knew and its keys:\n%s", text)
	}

	d.look(atWork("alpha"))

	if text := ansi.Strip(d.draw()); strings.Contains(text, "rex is lost") {
		t.Errorf("the error stays after a look that went well:\n%s", text)
	}
}

// TestWhatWentWrongGoesWithTheNextKey checks that an action that failed hides the keys only until the person goes on.
func TestWhatWentWrongGoesWithTheNextKey(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"))

	next, _ := d.Update(did{err: errors.New("no tab")})
	d.model = next.(model)
	if foot := ansi.Strip(d.foot()); !strings.Contains(foot, "no tab") {
		t.Fatalf("the foot reads %q, want what went wrong", foot)
	}

	d.press("space")

	if foot := ansi.Strip(d.foot()); !strings.Contains(foot, "q quit") {
		t.Errorf("after a key, the foot reads %q, want the keys", foot)
	}
}
