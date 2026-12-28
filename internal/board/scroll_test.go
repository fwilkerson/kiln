package board

import (
	"context"
	"fmt"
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
)

// TestAGestureReadsOneRowAtATime checks that a gesture over the list starts no read for each row that it passes. The
// reads would run side by side, and hold up the one that matters.
func TestAGestureReadsOneRowAtATime(t *testing.T) {
	m := withText(t, 100, 1)

	var reads []tea.Cmd

	update := func(msg tea.Msg) {
		next, read := m.Update(msg)
		m = next.(model)

		if read != nil {
			reads = append(reads, read)
		}
	}

	for range 5 {
		update(tea.MouseWheelMsg{X: 1, Y: headRows, Button: tea.MouseWheelDown})
	}

	if m.key != m.rows[5].key {
		t.Errorf("five events of the wheel select %q, want the fifth row down, %q", m.key, m.rows[5].key)
	}

	if len(reads) != 1 {
		t.Fatalf("the gesture started %d reads at once, want 1", len(reads))
	}

	update(reads[0]())

	if len(reads) != 2 {
		t.Fatal("nothing reads the row on which the gesture ended")
	}

	update(reads[1]())

	if m.shown.of.key != m.key || m.shown.text != "note 5" {
		t.Errorf("the board shows %q of %q, want the note of %q", m.shown.text, m.shown.of.key, m.key)
	}

	if len(reads) != 2 {
		t.Errorf("%d reads, want none after the last row's", len(reads))
	}
}

// TestAStalledReadEnds checks that a read which hangs gives way, since the next one waits for it.
func TestAStalledReadEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := withText(t, 100, 1)
		m.repo = stalled{}

		m, read := m.readSelected()
		answer := make(chan tea.Msg, 1)
		go func() { answer <- read() }()

		select {
		case msg := <-answer:
			if next, _ := m.Update(msg); next.(model).reading {
				t.Error("the board still waits for the read that ended")
			}
		case <-time.After(time.Minute):
			t.Error("the read still hangs after a minute")
		}
	})
}

// TestScrollingDrawsNoTextAgain checks that an event of the wheel costs as much on a long text as on a short one.
func TestScrollingDrawsNoTextAgain(t *testing.T) {
	for _, w := range []int{100, 200} {
		cost := func(lines int) float64 {
			var m tea.Model = withText(t, w, lines)

			return testing.AllocsPerRun(10, func() {
				m, _ = m.Update(tea.MouseWheelMsg{X: w - 1, Y: 40, Button: tea.MouseWheelDown})
				m.View()
			})
		}

		if short, long := cost(100), cost(1000); long > short*1.5 {
			t.Errorf("at %d columns, an event makes %.0f allocations on 1000 lines and %.0f on 100, want as many",
				w, long, short)
		}
	}
}

// TestTextFollowsItsSizeAndColors checks that a text is drawn again once anything that it is drawn from changes.
func TestTextFollowsItsSizeAndColors(t *testing.T) {
	m := withText(t, 100, 1)

	m.shown.text = "- one `two` three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen"
	was := m.draw()
	for name, msg := range map[string]tea.Msg{
		"size":   tea.WindowSizeMsg{Width: 60, Height: 50},
		"colors": tea.BackgroundColorMsg{Color: ansi.White},
		"text":   detailed{of: m.rows[0], text: "- another"},
	} {
		next, _ := m.Update(msg)
		changed := next.(model)

		fresh := changed
		fresh.theme = newTheme(name != "colors")
		if got := changed.draw(); got == was || got != fresh.draw() {
			t.Errorf("after a change of its %s, the text is drawn as\n%s", name, ansi.Strip(got))
		}
	}
}

// TestWheelMovesALine checks that each event moves the text by one line, as in less. A trackpad sends one for each line
// that the fingers move by, and some for their drift to a side.
func TestWheelMovesALine(t *testing.T) {
	m := withText(t, 100, 100)
	for _, step := range []struct {
		button tea.MouseButton
		want   int
	}{
		{tea.MouseWheelDown, 1},
		{tea.MouseWheelDown, 2},
		{tea.MouseWheelLeft, 2},
		{tea.MouseWheelRight, 2},
		{tea.MouseWheelUp, 1},
	} {
		next, _ := m.Update(tea.MouseWheelMsg{X: 1, Y: 40, Button: step.button})
		if m = next.(model); m.from != step.want {
			t.Errorf("after %v the text starts at line %d, want %d", step.button, m.from, step.want)
		}
	}
}

// stalled is a repository that never answers.
type stalled struct{ Repo }

// Spec implements [Repo].
func (stalled) Spec(ctx context.Context, _ string) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

// withText is a board of w columns with 26 rows. The first is selected, and its text has some lines.
func withText(t *testing.T, w, lines int) model {
	now := kiln.Now{Specs: []string{"long"}}
	for i := range recent {
		now.Log = append(now.Log, book.Event{What: string(job.Landed), Job: fmt.Sprint("job", i),
			At: time.Unix(int64(i), 0), Note: fmt.Sprint("note ", recent-i)})
	}

	m := newModel(t.Context(), nil)
	m.w, m.h = w, 50
	next, _ := m.showLook(looked{now: now})
	m = next.(model)
	next, _ = m.Update(detailed{of: m.rows[0], text: strings.Join(slices.Repeat([]string{"- a `line`"}, lines), "\n")})

	return next.(model)
}
