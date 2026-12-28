package board

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestMonitorSaysWhetherItLooks checks that the board and kiln status tell whether a monitor looks by itself, and that
// o does what the foot says it does.
func TestMonitorSaysWhetherItLooks(t *testing.T) {
	bugs, hunt := settings.Monitor{Name: "bugs"}, settings.Monitor{Name: "hunt"}

	for _, c := range []struct {
		name               string
		on, other          bool
		head, foot, status string
		does               string
	}{
		{"on", true, false, "1 of 2 monitors on", "o turn off", "bugs: has not looked yet", "off bugs"},
		{"off", false, false, "monitors off: kiln on", "o turn on", "bugs: off until kiln on bugs", "on bugs"},
		{"off beside one that is on", false, true, "1 of 2 monitors on", "o turn on", "bugs: off until kiln on bugs",
			"on bugs"},
	} {
		t.Run(c.name, func(t *testing.T) {
			now := kiln.Now{Monitors: []kiln.MonitorNow{{Monitor: bugs, On: c.on}, {Monitor: hunt, On: c.other}}}

			var last string

			m := newModel(t.Context(), switches{last: &last})
			m.w, m.h = 100, 40
			next, _ := m.showLook(looked{now: now})
			m = next.(model)

			text := ansi.Strip(m.draw())
			for _, want := range []string{c.head, c.foot} {
				if !strings.Contains(text, want) {
					t.Errorf("the board does not show %q:\n%s", want, text)
				}
			}

			row := ansi.Strip(m.monitor(60, &now.Monitors[0]))
			if off := strings.HasSuffix(row, " off"); off == c.on {
				t.Errorf("the monitor's row reads %q", row)
			}

			var out strings.Builder
			if Print(&out, now); !strings.Contains(out.String(), c.status) {
				t.Errorf("kiln status does not say %q:\n%s", c.status, out.String())
			}

			_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'o', Text: "o"}))
			if cmd == nil {
				t.Fatal("o does nothing")
			}

			if cmd(); last != c.does {
				t.Errorf("o turned %q, want %q", last, c.does)
			}
		})
	}
}

// switches is a [Repo] that takes down which monitor was turned on or off last.
type switches struct {
	Repo

	last *string
}

func (s switches) Off(_ context.Context, monitor string) error {
	*s.last = "off " + monitor
	return nil
}

func (s switches) On(_ context.Context, monitor string) error {
	*s.last = "on " + monitor
	return nil
}
