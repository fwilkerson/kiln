package board

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/cost"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
)

// News is the [Text] of some events for the coordinator, in at most so many bytes. Where they take more, keep gets all
// of it to put into newsFile, and News holds the start of each, and names that file. No line has more than 500, since
// Claude Code cuts one there.
func News(events []book.Event, most int, keep func(all string) error) (string, error) {
	texts := make([]string, len(events))

	for i, e := range events {
		var lines []string

		for l := range strings.SplitSeq(Text(e), "\n") {
			// A line that goes on is indented further, so that no words of a report stand where a line of
			// kiln's begins.
			lines = append(lines, strings.ReplaceAll(ansi.Wrap(l, 400, ""), "\n", "\n      "))
		}

		texts[i] = strings.Join(lines, "\n")
	}

	all := strings.Join(texts, "\n")
	if len(all) <= most {
		return all, nil
	}

	if err := keep(all); err != nil {
		return "", err
	}

	const rest = "This is cut off. Read all of it in " + newsFile + ", which the next long news replaces."

	left := most - len(rest)
	for i, text := range texts {
		texts[i] = startOf(text, left/(len(texts)-i)-len("\n"))
		left -= len(texts[i]) + len("\n")
	}

	return strings.Join(append(texts, rest), "\n"), nil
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
		} else if j.State == job.Queued {
			who = "not started"
		}

		state, says := string(j.State), ""
		if end, ok := book.End(now.Log, j.ID, j.Started); ok && j.Over() {
			state, says = end.What, strings.Join(append(slices.Clone(end.Reports), end.Note), " ")
		} else if says, _ = j.Says(); j.Waits() {
			says = withEarlier(says, j.Earlier())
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

// Text is what happened, for an agent that watches jobs to read. It is one line, and some more that are indented where
// work landed, waits for an accept or had nothing to land. What a session asks stands there in full, since whoever
// answers has to know it. [Layout] is the same for a person.
func Text(e book.Event) string {
	if hasOutcome(e) {
		return newsOf(e).brief()
	}

	id, note := e.Job, e.Note
	if fresh := e.NewReports(); len(fresh) > 0 && e.What != string(job.Dropped) {
		last := len(fresh) - 1
		note = withEarlier(note+" "+fresh[last], fresh[:last])
	}

	note = strings.Join(strings.Fields(flat(note)), " ")

	total := ""
	if says := costOf(e.JobTotalUSD, e.Run); says != "" {
		total = " (" + says + ")"
	}

	switch job.State(e.What) {
	case job.Working:
		return id + " is at work"
	case job.Queued:
		return id + " " + note
	case job.Dropped:
		return id + " was dropped" + total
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

// newsFile is where [kiln.Repo.KeepNews] keeps all of the news where [News] has to cut it.
const newsFile = ".git/kiln/news.txt"

// most is how many letters a line gives to what is only good to know. All of it is in the event.
const most = 200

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

// withEarlier is what a job says last, and the reports before that.
func withEarlier(says string, earlier []string) string {
	if len(earlier) == 0 {
		return says
	}

	return says + " It reported before: " + strings.Join(earlier, " ")
}

// startOf is as many whole lines of a text as fit into some bytes, or the start of the first one.
func startOf(text string, most int) string {
	if len(text) <= most {
		return text
	}

	if at := strings.LastIndex(text[:max(0, most+1)], "\n"); at > 0 {
		return text[:at]
	}

	first, _, _ := strings.Cut(text, "\n")

	return strings.ToValidUTF8(first[:min(len(first), max(0, most-len("…")))], "") + "…"
}
