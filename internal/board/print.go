package board

import (
	"fmt"
	"io"

	"github.com/fwilkerson/kiln/internal/kiln"
)

// Print writes the board as plain text, for an agent or a pipe to read.
func Print(out io.Writer, now kiln.Now) {
	fmt.Fprintf(out, "%s at %s\n", now.Name, now.Tip)
	for _, j := range now.Jobs {
		who := "at work"
		if j.Waits() {
			who = "waits on you"
		} else if j.Over() {
			who = "over"
		}

		says, _ := j.Says()
		fmt.Fprintf(out, "job %s: %s, %s: %s\n", j.ID, j.State, who, says)
	}

	for _, t := range now.Tabs {
		who := "at work"
		if t.Waits() {
			who = "waits on you"
		}

		fmt.Fprintf(out, "tab %s: %s, %s: %s\n", t.Block, t.Name, who, t.Says())
	}

	for _, spec := range now.Specs {
		fmt.Fprintf(out, "spec %s: not built. Next: kiln build %s\n", spec, spec)
	}

	for _, m := range now.Monitors {
		state := m.Last.What
		if state == "" {
			state = "has not looked yet"
		}

		if m.Off {
			state += ", off"
		}

		fmt.Fprintf(out, "monitor %s: %s %s\n", m.Name, state, m.Last.Note)
	}

	for _, file := range now.Lacking {
		fmt.Fprintf(out, "file %s: %s\n", file, uncounted(file))
	}

	if now.Wrong != nil {
		fmt.Fprintf(out, "wrong: %v\n", now.Wrong)
	}

	if !now.Scheduled {
		fmt.Fprintln(out, "No monitor looks by itself. Next: kiln on")
	}
}
