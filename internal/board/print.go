package board

import (
	"fmt"
	"io"

	"github.com/fwilkerson/kiln/internal/kiln"
)

// Print writes the board as plain text, for an agent or a pipe to read. Each thing on it takes one line, whatever a
// check or a session wrote, and nothing is left out.
func Print(out io.Writer, now kiln.Now) {
	line := func(format string, args ...any) { fmt.Fprintln(out, flat(fmt.Sprintf(format, args...))) }
	line("%s at %s", now.Name, now.Tip)
	for _, j := range now.Jobs {
		who := "at work"
		if j.Waits() {
			who = "waits on you"
		} else if j.Over() {
			who = "over"
		}

		says, _ := j.Says()
		line("job %s: %s, %s: %s", j.ID, j.State, who, says)
	}

	for _, t := range now.Tabs {
		who := "at work"
		if t.Waits() {
			who = "waits on you"
		}

		line("tab %s: %s, %s: %s", t.Block, t.Name, who, t.Says())
	}

	for _, spec := range now.Specs {
		line("spec %s: not built. Next: kiln build %s", spec, spec)
	}

	for _, m := range now.Monitors {
		state := m.Last.What
		if state == "" {
			state = "has not looked yet"
		}

		if m.Off {
			state += ", off"
		}

		line("monitor %s: %s %s", m.Name, state, m.Last.Note)
	}

	for _, file := range now.Lacking {
		line("file %s: %s", file, uncounted(file))
	}

	if now.Wrong != nil {
		line("wrong: %v", now.Wrong)
	}

	if !now.Scheduled {
		line("No monitor looks by itself. Next: kiln on")
	}
}
