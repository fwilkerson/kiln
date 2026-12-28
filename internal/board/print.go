package board

import (
	"cmp"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/cost"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
)

// Line is what happened on one line, for an agent that watches jobs to read. What a session asks stands there in full,
// since whoever answers has to know it.
func Line(e book.Event) string {
	id, note := e.Job, strings.Join(strings.Fields(flat(e.Note)), " ")
	total := ""
	if says := costOf(e.JobTotalUSD, e.Run); says != "" {
		total = " (" + says + ")"
	}

	switch job.State(e.What) {
	case job.Working:
		return id + " is at work"
	case job.Landed:
		return id + " landed" + total + ": " + first(e.Note)
	case job.Done:
		return id + " ended with nothing to land" + total + ": " + first(e.Note)
	case job.Dropped:
		return id + " was dropped" + total
	case job.Ready:
		why, _, _ := strings.Cut(e.Note, "\n") // the session's own report follows
		return id + " waits for the developer to look at its work: " + flat(why)
	case job.Asks:
		return id + " asks: " + note
	case job.Permission:
		return id + " asks what only the developer can answer, in its tab: " + note
	case job.Stuck:
		return id + " cannot go on without the developer: " + note
	case job.Stopped:
		return id + " stopped, and waits for the developer: " + note
	case book.Spent:
		on := ""
		if e.Review != "" {
			on = " on " + e.Review
		}

		return cmp.Or(id, "the coordinator") + " spent" + on + ": " + costOf(e.SpentUSD, e.Run)
	case book.Broken:
		return "the monitor " + e.From + " is broken: " + ansi.Truncate(note, most, "…")
	}

	return strings.TrimSuffix(cmp.Or(id, "the monitor "+e.From)+": "+e.What+" "+ansi.Truncate(note, most, "…"), " ")
}

// News is [Line] for the coordinator, with the whole report of a session, since nothing else tells it what surprised
// that one. Claude Code passes on 500 characters of a line, and 3000 of what comes at once.
func News(e book.Event) string {
	parts, report := []string{Line(e)}, strings.TrimSpace(e.Note)

	switch job.State(e.What) {
	case job.Landed, job.Done, job.Ready:
		if !strings.HasSuffix(parts[0], report) {
			parts = append(parts, strings.Split(report, "\n")...)
		}
	}

	for i, part := range parts {
		parts[i] = ansi.Wrap(flat(part), 400, "")
	}

	lines, left := strings.Split(strings.Join(parts, "\n"), "\n"), 2500
	for i, line := range lines {
		if left -= len("\n  ") + len(line); left < 0 {
			lines = append(lines[:i], "The rest of the report is in .git/kiln/log.jsonl.")
			break
		}
	}

	return strings.Join(lines, "\n  ") // so that no report passes for a line of kiln's
}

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

		state, says := string(j.State), ""
		if end, ok := book.End(now.Log, j.ID, j.Started); ok && j.Over() {
			state, says = end.What, end.Note
		} else {
			says, _ = j.Says()
		}

		if cost := costOf(j.USD, j.Run); cost != "" {
			who += ", " + cost
		}

		line("job %s: %s, %s: %s", j.ID, state, who, says)
	}

	for _, t := range now.Tabs {
		who := "at work"

		switch {
		case t.Waits():
			who = "waits on you"
		case t.Idle():
			who = "idle"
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

		if !m.On {
			state = "off until kiln on " + m.Name + ", " + state
		}

		line("monitor %s: %s %s", m.Name, state, m.Last.Note)
	}

	for _, file := range now.Lacking {
		line("file %s: %s", file, howToCount(file))
	}

	if now.Wrong != nil {
		line("wrong: %v", now.Wrong)
	}
}

// most is how many letters a line gives to what is only good to know. All of it is in the event.
const most = 200

// sentence matches the first sentence of a text on one line.
var sentence = regexp.MustCompile(`^.*?[.!?](?: |$)`)

// costOf says what a session cost, and what it ran with, such as "$3.40 with claude-opus-5-6 at medium". It is "" where
// the cost is not known.
func costOf(usd float64, run cost.Run) string {
	says := dollars(usd)
	if says == "" {
		return ""
	}

	if run.Model != "" {
		says += " with " + run.Model
	}

	if run.Effort != "" {
		says += " at " + run.Effort
	}

	return says
}

// dollars writes an amount in at most 6 letters, or "" where it is less than a cent, as before a session told any.
func dollars(usd float64) string {
	switch {
	case usd < 0.005:
		return ""
	case usd < 99.995:
		return fmt.Sprintf("$%.2f", usd)
	}

	return fmt.Sprintf("$%.0f", usd)
}

// first is the first sentence of a report.
func first(report string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(report), "\n")
	line = flat(line)

	return ansi.Truncate(strings.TrimSpace(cmp.Or(sentence.FindString(line), line)), most, "…")
}
