package board

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/report"
)

// Layout is [Text] for a person at a terminal of some columns: where work landed, waits or had nothing to land, its
// parts stand below each other, in color. Every other event takes a line. The colors are those that the terminal has
// for these names, so they read on any background.
func Layout(e book.Event, columns int) string {
	if !hasOutcome(e) {
		return Text(e)
	}

	const indent, labels = 2, 10

	var (
		o     = newsOf(e)
		w     = max(40, min(columns, 120))
		usual = lipgloss.NewStyle()
		dim   = usual.Faint(true)
		mark  = usual.Foreground(lipgloss.Green)
		says  = "✓ " + e.What
		out   strings.Builder
	)

	// write writes a text in lines that begin at the column from.
	write := func(from int, text string, style lipgloss.Style) {
		for i, l := range strings.Split(text, "\n") {
			for k, part := range strings.Split(ansi.Wrap(l, w-from, ""), "\n") {
				if i+k > 0 {
					out.WriteString("\n" + strings.Repeat(" ", from))
				}

				out.WriteString(style.Render(strings.TrimRight(part, " ")))
			}
		}
	}

	list := func(head string, entries []entry) {
		if len(entries) == 0 {
			return
		}

		out.WriteString("\n\n  " + dim.Render(head))

		for _, entry := range entries {
			out.WriteString("\n  " + entry.style.Render(fmt.Sprintf("%-*s", labels, entry.label)))
			write(indent+labels, entry.text, entry.style)
		}
	}

	if e.What == string(job.Ready) {
		mark, says = usual.Foreground(lipgloss.Yellow), "? waits"
	}

	out.WriteString(mark.Render(says) + "  " + strings.Join(slices.Concat([]string{oneLine(e.Job)}, o.spent()), "  "))

	for _, first := range []string{oneLine(e.Note), o.Lead} {
		if first != "" {
			out.WriteString("\n\n  ")
			write(indent, unmarked(first), usual)
		}
	}

	list(kilnSaw, o.kilnSaw())
	list(sessionSays, o.sessionSays())

	foot := "The board shows the whole report"
	if e.What == string(job.Ready) {
		foot = "kiln accept " + oneLine(e.Job) + " lands it. The board shows the diff, and the whole report"
	}

	if e.What == string(job.Ready) || !o.isWhole() {
		out.WriteString("\n\n  " + dim.Render(foot))
	}

	out.WriteString("\n")

	return out.String()
}

// The heads of the two parts. What a session wrote never stands where one of them does. See [outcomeOf].
const (
	kilnSaw     = "KILN SAW"
	sessionSays = "THE SESSION SAYS"
)

// logFile holds each report whole.
const logFile = ".git/kiln/log.jsonl"

// entry is one thing that either part tells, with its label, such as "gate" or "left".
type entry struct {
	label string
	text  string // on one line, but for the line breaks of kiln's own
	style lipgloss.Style
}

// outcome is how work ended, or why it waits: what kiln saw, and what the session says, each from its own source.
type outcome struct {
	book.Event

	report.Report

	// unreported are the reviews that ran, and of which no item says what they found.
	unreported []string
}

// brief is the outcome for an agent to read, a line for each part. Every line but the first is indented, so that
// nothing that a session wrote passes for a line of kiln's.
func (o outcome) brief() string {
	id := oneLine(o.Job)

	var lines []string

	switch job.State(o.What) {
	case job.Ready:
		lines = append(lines, id+" waits for the developer to look at its work: "+oneLine(o.Note))
	case job.Done:
		lines = append(lines, id+" ended with nothing to land")
	default:
		lines = append(lines, id+" landed")
	}

	says := ""
	if o.What == string(job.Ready) {
		says = o.Lead
	} else if o.Lead != "" {
		lines[0] += ": " + o.Lead
	}

	if saw := o.sawInBrief(); saw != "" {
		lines = append(lines, "kiln saw: "+saw)
	}

	if says = strings.TrimSpace(says + " " + o.tally()); says != "" {
		lines = append(lines, "session says: "+says)
	}

	for _, said := range shortened(o.Rest) {
		lines = append(lines, "says: "+said)
	}

	if len(o.unreported) > 0 {
		lines = append(lines, "not said: what "+joinAnd(o.unreported)+" found, and what became of it")
	}

	for _, i := range o.Items {
		if i.Kind != report.Left && i.Kind != report.Changed && i.Kind != report.Filed {
			continue
		}

		by := source(i)
		if by != "" {
			by = " " + by
		}

		text := string(i.Kind) + by + ": " + strings.TrimSuffix(oneLine(i.Text), ".")
		if i.Why != "" {
			text += ". Why: " + strings.TrimSuffix(oneLine(i.Why), ".")
		}

		lines = append(lines, text)
	}

	if !o.isWhole() {
		lines = append(lines, "the whole report is in "+logFile)
	}

	// Claude Code passes on 500 characters of a line that a monitor of an agent prints. A line that goes on is indented
	// further, so that no words of a report stand where a line of kiln's begins.
	for i, l := range lines {
		lines[i] = strings.ReplaceAll(ansi.Wrap(l, 390, ""), "\n", "\n      ")
	}

	return strings.Join(lines, "\n  ")
}

// gateSays is how the gate passed. Main may have moved on while the work waits.
func (o outcome) gateSays() string {
	says := "passed on main as it is now"

	switch {
	case o.Saw.Merged:
		says = "passed on main, and then you merged the work yourself"
	case o.What == string(job.Ready):
		says = fmt.Sprintf("passed on main at %.7s", o.Saw.Base)
	}

	if took := time.Duration(o.Saw.GateSeconds * float64(time.Second)); took >= time.Second {
		says += ", in " + shortDuration(took)
	}

	return says
}

// isWhole is whether the lead is all that the session reported.
func (o outcome) isWhole() bool {
	return len(o.Reports) == 0 || len(o.Reports) == 1 && oneLine(o.Reports[0]) == o.Lead
}

// kilnSaw is what kiln knows by itself. It holds no word of the session but the names of folders.
func (o outcome) kilnSaw() (all []entry) {
	saw, dim := o.Saw, lipgloss.NewStyle().Faint(true)
	if saw == nil {
		return nil
	}

	add := func(label, text string) { all = append(all, entry{label: label, text: text, style: dim}) }

	if saw.Base != "" {
		add("gate", o.gateSays())
	}

	if o.What == string(job.Done) {
		add("change", "none that main lacks")
		return all
	}

	reviews := "none, so nobody reviewed this work"
	if len(saw.Reviews) > 0 {
		reviews = strings.Join(commandsOf(saw), ", then ") + ". " + capital(lateCommits(saw))
	}

	add("reviews", reviews)

	if saw.Range != "" {
		add("change", fmt.Sprintf("%s, %s, +%d −%d\n%s", counted(saw.Commits, "commit"), counted(saw.Files, "file"),
			saw.Added, saw.Deleted, foldersOf(saw)))
	}

	return all
}

// markdown is the outcome for the board: what kiln saw, what the session says, and below them each whole report in
// quotes, so that no heading in one passes for kiln's. What the developer read before comes last there. An event with
// no more than a note shows just that. commits describes what landed, or is "".
func (o outcome) markdown(commits string) string {
	if o.Saw == nil && len(o.Reports) == 0 { // such as for a job that was dropped
		return strings.TrimSpace(o.Note + "\n\n" + commits)
	}

	var text strings.Builder

	if o.Note != "" {
		text.WriteString(o.Note + "\n\n")
	}

	if o.Lead != "" {
		text.WriteString(o.Lead + "\n\n")
	}

	list := func(head string, entries []entry) {
		if len(entries) > 0 {
			text.WriteString("### " + head + "\n\n")
		}

		for _, e := range entries {
			fmt.Fprintf(&text, "- **%s:** %s\n", e.label, strings.ReplaceAll(e.text, "\n", "  \n  "))
		}

		text.WriteString("\n")
	}

	list(kilnSaw, o.kilnSaw())
	list(sessionSays, o.sessionSays())

	fresh := o.NewReports()
	if known := len(o.Reports) - len(fresh); known > 0 && len(fresh) > 0 {
		text.WriteString("### WHAT IT REPORTED SINCE THE WORK LAST WAITED\n\n" + quoted(fresh))
		text.WriteString("### WHAT IT REPORTED BEFORE THAT\n\n" + quoted(o.Reports[:known]))
	} else if len(o.Reports) > 0 {
		text.WriteString("### THE WHOLE REPORT\n\n" + quoted(o.Reports))
	}

	return text.String() + commits
}

// sawInBrief is [outcome.kilnSaw] on one line, with the commits for git and what the job took.
func (o outcome) sawInBrief() string {
	var all []string

	if saw := o.Saw; saw != nil {
		if saw.Base != "" {
			gate := "gate passed"
			if saw.Merged {
				gate += ", and then the developer merged the work"
			}

			all = append(all, gate)
		}

		if o.What == string(job.Done) {
			all = append(all, "no change that main lacks")
		} else {
			reviews := "nobody reviewed it"
			if len(saw.Reviews) > 0 {
				reviews = joinAnd(commandsOf(saw)) + " ran, and " + lateCommits(saw)
			}

			all = append(all, reviews)
		}

		if saw.Range != "" {
			from, to, _ := strings.Cut(saw.Range, "..")
			dots := ".."
			if rest, merged := strings.CutPrefix(to, "."); merged {
				dots, to = "...", rest
			}

			all = append(all, fmt.Sprintf("%.7s%s%.7s, %s +%d -%d", from, dots, to, counted(saw.Files, "file"),
				saw.Added, saw.Deleted))
		}
	}

	if spent := o.spent(); len(spent) > 0 {
		all = append(all, strings.Join(spent, ", "))
	}

	return strings.Join(all, "; ")
}

// sessionSays is what the session says, with what it left first.
func (o outcome) sessionSays() (all []entry) {
	usual := lipgloss.NewStyle()
	dim, open := usual.Faint(true), usual.Foreground(lipgloss.Yellow)

	if len(o.unreported) > 0 {
		all = append(all, entry{"not said", "What " + joinAnd(o.unreported) + " found, and what became of it.", open})
	}

	for _, i := range o.Items {
		e := entry{label: string(i.Kind), text: unmarked(oneLine(i.Text)), style: dim}
		if i.Kind != report.Filed { // which names a file
			e.text = withFullStop(capital(e.text))
		}

		if i.Why != "" {
			e.text += "\nWhy: " + withFullStop(unmarked(oneLine(i.Why)))
		}

		if by := source(i); by != "" {
			e.text += " " + by
		}

		switch i.Kind {
		case report.Left, report.Changed:
			e.style = open
		case report.Filed:
			e.style = usual
		}

		all = append(all, e)
	}

	for _, said := range shortened(o.Rest) {
		all = append(all, entry{"says", unmarked(said), usual})
	}

	return all
}

// spent is how long the job took and what it cost, as far as kiln knows either.
func (o outcome) spent() (all []string) {
	if o.JobSeconds > 0 {
		all = append(all, shortDuration(time.Duration(o.JobSeconds*float64(time.Second))))
	}

	if cost := dollars(o.JobTotalUSD); cost != "" {
		all = append(all, cost)
	}

	return all
}

// tally counts what became of the finds of the reviews, or says that they found nothing. It is "" where the report
// tells neither.
func (o outcome) tally() string {
	var (
		ran   []string
		parts []string
		all   int
	)

	if o.Saw != nil {
		for _, r := range o.Saw.Reviews {
			skill, _, _ := strings.Cut(r.Review, " ")
			ran = append(ran, skill)
		}
	}

	for _, kind := range []report.Kind{report.Fixed, report.Filed, report.Left, report.Changed} {
		n := 0

		for _, i := range o.Items {
			if i.Kind == kind && i.IsFind(ran) {
				n += i.Count
			}
		}

		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, kind))
			all += n
		}
	}

	switch {
	case all > 0:
		return counted(all, "find") + ": " + strings.Join(parts, ", ")
	case len(ran) > 0 && len(o.unreported) == 0 && o.Known == 0: // else the items lack what was found before
		return joinAnd(ran) + " found nothing"
	}

	return ""
}

// capital begins a text with a capital letter, unless its first word is a name, as of a file or a function.
func capital(text string) string {
	word, _, _ := strings.Cut(text, " ")
	if strings.ContainsFunc(strings.TrimRight(word, ",:;."), func(r rune) bool { return !unicode.IsLower(r) }) {
		return text
	}

	first, size := utf8.DecodeRuneInString(text)

	return string(unicode.ToUpper(first)) + text[size:]
}

// commandsOf names each review that ran, in order.
func commandsOf(saw *job.Saw) (all []string) {
	for _, r := range saw.Reviews {
		all = append(all, oneLine(r.Review))
	}

	return all
}

// counted is a number of things, such as "1 file" or "2 files".
func counted(n int, thing string) string {
	if n != 1 {
		thing += "s"
	}

	return fmt.Sprintf("%d %s", n, thing)
}

// foldersOf names the folders in which files changed.
func foldersOf(saw *job.Saw) string {
	const most = 6

	var all []string

	for _, folder := range saw.Folders[:min(most, len(saw.Folders))] {
		if folder == "." {
			folder = "the top folder"
		}

		all = append(all, oneLine(folder))
	}

	if more := len(saw.Folders) - most; more > 0 {
		all = append(all, fmt.Sprintf("and %d more", more))
	}

	return strings.Join(all, ", ")
}

// hasOutcome is whether an event tells of work that landed, that waits for an accept, or that there was none.
func hasOutcome(e book.Event) bool {
	return slices.Contains([]job.State{job.Landed, job.Ready, job.Done}, job.State(e.What))
}

// joinAnd joins names as a sentence does, such as "a, b and c".
func joinAnd(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}

	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// lateCommits says how many commits came after the last review began.
func lateCommits(saw *job.Saw) string {
	late := slices.MinFunc(saw.Reviews, func(a, b job.RanReview) int { return a.Later - b.Later }).Later

	what := "the last commit"
	if late > 1 {
		what = fmt.Sprintf("the last %d commits", late)
	}

	if late > saw.Commits { // main got them as one
		what = strings.Replace(what, "the", "the session's", 1)
	}

	switch n := len(saw.Reviews); {
	case late < 0:
		return "kiln cannot tell what came after"
	case late == 0 && n == 1:
		return "it saw every commit"
	case late == 0:
		return "between them, they saw every commit"
	case n == 1:
		return what + " came after it"
	case n == 2:
		return what + " came after both"
	}

	return what + " came after them all"
}

// newsOf is [outcomeOf] for whoever heard of the job as it last waited: it tells of the reports that came since. Where
// none did, the lead still says what the work does.
func newsOf(e book.Event) outcome {
	all := outcomeOf(e)
	if e.Known == 0 {
		return all
	}

	lead := all.Lead
	e.Reports = e.NewReports()
	all.Report = outcomeOf(e).Report
	all.Lead = cmp.Or(all.Lead, lead)

	return all
}

// oneLine is a text on one line, without the escape sequences and control characters that could move or reorder what
// stands beside it.
func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(flat(text), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Bidi_Control, r)
	}), " ")
}

// outcomeOf takes an event apart. A lead that holds the head of a part would pass for that part, since it stands above
// both. So it goes with the rest of what the session says.
func outcomeOf(e book.Event) outcome {
	o := outcome{Event: e, Report: report.Read(e.Reports...)}

	o.Lead = oneLine(o.Lead)

	head := strings.ToUpper(unmarked(o.Lead))
	if strings.Contains(head, kilnSaw) || strings.Contains(head, sessionSays) {
		o.Rest, o.Lead = append([]string{o.Lead}, o.Rest...), ""
	}

	if e.Saw == nil {
		return o
	}

	for _, ran := range e.Saw.Reviews {
		skill, _, _ := strings.Cut(ran.Review, " ")
		if !slices.ContainsFunc(o.Items, func(i report.Item) bool { return i.Tells(skill) }) {
			o.unreported = append(o.unreported, skill)
		}
	}

	return o
}

// quoted quotes reports in Markdown, one below the other. None can end its quote.
func quoted(said []string) string {
	var all []string

	for _, text := range said {
		all = append(all, "> "+strings.ReplaceAll(plain.Text(strings.ReplaceAll(text, "\r", "")), "\n", "\n> "))
	}

	return strings.Join(all, "\n\nAnd later:\n\n") + "\n\n"
}

// shortened is the start of a report that has no items. The whole of it is on the board and in the log.
func shortened(said []string) (all []string) {
	left := 1500

	for _, text := range said {
		text = oneLine(text)
		if n := utf8.RuneCountInString(text); n > left {
			return append(all, ansi.Truncate(text, left, "")+"…")
		} else {
			left -= n
		}

		all = append(all, text)
	}

	return all
}

// source names the review that found an item, and how many finds that stands for, as "(code-review, 2)".
func source(i report.Item) string {
	var parts []string
	if i.By != "" {
		parts = append(parts, oneLine(i.By))
	}

	if i.Count > 1 {
		parts = append(parts, fmt.Sprint(i.Count))
	}

	if len(parts) == 0 {
		return ""
	}

	return "(" + strings.Join(parts, ", ") + ")"
}

// unmarked leaves the marks for headings, code and bold words out of a line of Markdown.
func unmarked(line string) string { return ansi.Strip(theme{}.line(line, lipgloss.NewStyle())) }

// withFullStop ends a text with a full stop, unless it has an end.
func withFullStop(text string) string {
	if last, _ := utf8.DecodeLastRuneInString(text); strings.ContainsRune(".!?…", last) {
		return text
	}

	return text + "."
}
