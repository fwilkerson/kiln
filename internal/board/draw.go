package board

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	headRows = 2
	// footRows is the rule above the foot, and its first line. The words that the person writes stand below that.
	footRows = 2
	// wide is the width from which the details stand beside the list, and not below it.
	wide = 150
	// strip is how many looks of a monitor the board shows.
	strip = 12
)

var (
	spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	bars    = []rune("▁▂▃▄▅▆▇█")
)

// The help, around the list of helpKeys.
const (
	helpStart = "Each job is a Claude Code session in a tab of its own, with a branch and a worktree of its own. A " +
		"session that you started in this repository yourself is here too, while it works or asks something, and the " +
		"coordinator for as long as it is open. kiln never closes them, and lands nothing for them."
	helpEnd = "A job waits on you when its session asks something, when its work was refused too often, or when it " +
		"changes a file that you want to see first: those that \"ask\" in .kiln/kiln.json names, and all in " +
		".kiln/ and .claude/. To answer, go to its tab and talk to it. All other work lands by itself, and its spec " +
		"or report goes with it. A job that kiln build --after has wait for others starts by itself after " +
		"those landed. If work turns out wrong, file a bug with /kiln:bug in Claude Code. For another " +
		"wish, write a spec with /kiln:spec."
)

var helpKeys = [][2]string{
	{"↑ ↓", "select"},
	{"⏎", "go to the tab of the job or the session, or of a monitor's session, or build the spec"},
	{"C", "go to the tab of the coordinator, whatever is selected. kiln coordinate starts one"},
	{"d u", "scroll the text by half a page, down or up. space or f, and b, do so by a page"},
	{"m", "say something to the session, from here, or answer its question in words of your own. A question's last step takes none, and neither does a permission. esc keeps what you wrote, and m brings it back"},
	{"1-9", "answer the question that the session asks, or let it do what it asks to do"},
	{"← →", "go to another part of the question, such as on from one that takes several choices"},
	{"c", "confirm what the question marks with " + claude.Mark + ", as ⏎ does in its tab"},
	{"e", "read the diff of work that waits for you, or that landed. It opens with the list of its files: ↑ ↓ pick one, ⏎ reads on there, and e opens the list again. n and N go to the next and the previous change"},
	{"s", "read the task of a job at work over the whole board, or the spec or the bug of work that waits for you. There and in the diff, ↑ ↓ and ⏎ scroll by a line, g and G go to the start and the end, and q or esc goes back. / searches the text: n and N then go from match to match, and esc ends the search. A capital has case count"},
	{"a", "accept: land work that waits for you, and close its tab"},
	{"x", "drop a job: close its tab, and delete its work"},
	{"r", "have a monitor look for work now"},
	{"o", "turn a monitor on or off. One that is on looks by itself whenever it is due, also while the board is closed"},
	{"/", "find a job at work or long over by a part of its name, or by its kind: spec, bug, or the name of a monitor. What waits on you stays on the list. ⏎ has the keys act on the rows again, and esc shows all"},
	{"q", "quit. Sessions go on without the board"},
}

// line is a line of the list: a row, the title of a part, how much the list leaves out, or nothing.
type line struct {
	row   *row
	title string
	left  int
}

// View implements [tea.Model].
func (m model) View() tea.View {
	v := tea.NewView(m.draw())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "kiln " + m.now.Name
	v.ProgramStatus = m.status()

	return v
}

// below is the line below the head: what the person looks for, in the list or in the text, and what is wrong, such as a
// look that failed, for as long as that lasts.
func (m model) below() string {
	wrong := m.unseen()
	if wrong == "" && m.now.Wrong != nil {
		wrong = m.now.Wrong.Error()
	}

	says := func(w int) string {
		switch {
		case m.search.on:
			return m.search.line(m.theme, w)
		case m.sheet == diffSheet:
			return ""
		}

		return m.find.line(m.theme, w)
	}

	if wrong == "" {
		return says(m.w)
	}

	line := says(m.w / 2)

	return line + ansi.Truncate(m.trouble(wrong), m.w-ansi.StringWidth(line), "…")
}

// bodyRows is the room between the head and the foot. The words that the person writes may take all of it.
func (m model) bodyRows() int {
	h := m.h - headRows - footRows
	if m.to != nil {
		h -= m.input.Height()
	}

	return max(0, h)
}

func (m model) columns(w int, mark, name, says, when string) string {
	nameW := min(28, w/3)
	when = fmt.Sprintf("%6s", when)

	return mark + " " + fit(cutMiddle(name, nameW), nameW) + " " + fit(says, w-nameW-3-len(when)) + when
}

func (m model) detailSize() (w, h int) {
	if m.sheet != reportSheet {
		return m.w, m.bodyRows()
	}

	listW, listH := m.listSize()
	if m.w >= wide {
		return m.w - listW - 2, listH
	}

	return m.w, max(0, m.bodyRows()-listH-1)
}

// details is the lower or the right part: what is selected, or the help, from the line it is scrolled to. Where that is
// not all, the last row says how much is out of sight, and which key shows it, but not in a diff.
func (m model) details() []string {
	all, from, room := m.scrolled()

	to := min(len(all), from+room)

	var out []string

	inDiff := m.showsDiff() && !m.help // the foot has its keys, and the panel floats where the sign would be

	if from > 0 && !inDiff {
		out = append(out, fmt.Sprintf("↑ %d more: b", from))
	}

	if to < len(all) && !inDiff {
		out = append(out, fmt.Sprintf("↓ %d more: space", len(all)-to))
	}

	shown := slices.Clone(all[from:to])
	if !m.help {
		for i := range shown {
			shown[i] = lipgloss.StyleRanges(shown[i], m.search.found.marks[from+i]...)
		}
	}

	if len(out) > 0 {
		shown = append(shown, m.dim.Render(strings.Join(out, " · ")))
	}

	_, h := m.detailSize()
	status := m.statusRows()

	rows := append(padded(shown, h-len(status)), status...)
	if m.showsPanel() {
		rows = m.floatPanel(rows)
	}

	return rows
}

// diffHead says what the diff is of, and how much changed.
func (m model) diffHead() string {
	r, _ := m.selected()

	state := "landed"
	if r.ready() {
		state = "waits"
	}

	d := m.shown.diff

	added, deleted := 0, 0
	for _, f := range d.files {
		added, deleted = added+f.Added, deleted+f.Deleted
	}

	head := " " + m.bold.Render(flat(r.name())) + "  " +
		m.dim.Render(state+" · "+counted(len(d.files), "file")) + " " + m.lineCounts(added, deleted)
	if d.trouble != "" {
		head += m.theme.bad.Render("  without your colors: " + d.trouble)
	}

	return ansi.Truncate(head, m.w, "…")
}

func (m model) draw() string {
	if m.w < 40 || m.h < 12 {
		return "The board needs 40 columns and 12 rows."
	}

	// Until the diff is read, the board draws what it was opened over.
	if m.sheet == diffSheet && !m.shows() && m.behind.shown.of.key == m.key {
		m = m.closeSheet()
		if m.line == "" {
			m.line = "reads the diff …"
		}
	}

	rule := m.frame.Render(strings.Repeat("─", m.w))
	body := m.details()
	if m.sheet == reportSheet {
		body = m.withList(body, rule)
	}

	if m.to != nil { // the foot holds the words
		if why := m.refuses(); why != "" {
			rule = m.trouble(why)
		} else if m.bad && m.line != "" {
			rule = m.trouble(m.line)
		}
	}

	return strings.Join(slices.Concat([]string{m.head(), m.below()}, body, []string{rule, m.foot()}), "\n")
}

func (m model) foot() string {
	switch {
	case m.to != nil:
		return ansi.Truncate(" to "+flat(m.to.name()), m.w-2, "…") + " ›\n" + m.input.View()
	case m.sure != nil:
		return m.theme.bad.Render(cutMiddle(" "+m.sure.text, m.w))
	case m.line != "" && m.bad:
		return m.trouble(m.line)
	case m.line != "":
		return m.good.Render(ansi.Truncate(" "+flat(m.line), m.w, "…"))
	}

	r, _ := m.selected()
	does := m.hints(r)

	switch {
	case m.find.typing:
		does = [][2]string{{"↑ ↓", "select"}, {"⏎", "use the keys on it"}, {"esc", "show all"}}
	case m.help:
		does = [][2]string{{"d u", "half a page"}, {"space b", "a page"}, {"any other key", "closes the help"}}
	case m.search.typing:
		does = [][2]string{{"⏎", "use the keys on the text"}, {"esc", "end the search"}}
	case m.search.on:
		does = [][2]string{{"n N", "next and previous match"}, {"esc", "end the search"}, {"q", "back"}}
	case m.showsDiff():
		does = m.diffHints(r)
	}

	var keys []string
	for _, k := range does {
		keys = append(keys, m.you.Render(k[0])+" "+m.dim.Render(k[1]))
	}

	return ansi.Truncate(" "+strings.Join(keys, m.frame.Render(" · ")), m.w, "…")
}

// head says how the project does as a whole, or what a diff is of.
func (m model) head() string {
	if m.showsDiff() {
		return m.diffHead()
	}

	left := " " + m.bold.Render(flat(m.now.Name)) + " " + m.dim.Render(flat(m.now.Tip))

	var right []string

	if took := gateSeconds(m.now.Log, strip); len(took) > 0 {
		last := time.Duration(took[len(took)-1] * float64(time.Second)).Round(100 * time.Millisecond)
		right = append(right, m.dim.Render("gate "+last.String()+" ")+m.agent.Render(chart(took)))
	}

	on := 0

	for _, w := range m.now.Monitors {
		if w.On {
			on++
		}
	}

	switch all := len(m.now.Monitors); {
	case on > 0:
		right = append(right, m.good.Render("●")+m.dim.Render(fmt.Sprintf(" %d of %d monitors on", on, all)))
	case all > 0:
		right = append(right, m.found.Render("○")+m.dim.Render(" monitors off: kiln on"))
	}

	end := ansi.Truncate("  "+strings.Join(right, "   ")+" ", m.w*2/3, "…")

	return fit(left, m.w-ansi.StringWidth(end)) + end
}

// helpLines is the help in lines of w columns.
func (m model) helpLines(w int) []string {
	const keyW = 8

	wrap := func(text string, w int) []string { return strings.Split(ansi.Wrap(text, w, ""), "\n") }
	lines := append(wrap(helpStart, w), "")

	for _, k := range helpKeys {
		key := k[0]
		for _, l := range wrap(k[1], w-keyW) {
			lines = append(lines, fit("  "+key, keyW)+l)
			key = ""
		}
	}

	lines = append(append(lines, ""), wrap(helpEnd, w)...)
	square := "▪"

	return append(append(lines, ""), wrap("Each square is one look of a monitor: "+m.good.Render(square)+
		" found nothing, "+m.found.Render(square)+" found work, "+m.theme.bad.Render(square)+" failed.", w)...)
}

// lines is all there is to show of the selected row, or the help, in lines that fit into w columns behind a space.
func (m model) lines(w int) []string {
	_, ok := m.selected()
	switch {
	case m.help:
		return m.helpLines(w - 1)
	case !ok && m.lost != nil:
		return m.page("kiln cannot see what goes on, and tries again each second.\n\n"+
			plain.Fence("text", m.lost.Error()), false, w-1)
	case !ok && !m.known:
		return m.page("kiln looks at what goes on.", false, w-1)
	case !ok && m.find.wants() != "":
		return m.page("Nothing has this in its name or kind.", false, w-1)
	case !ok:
		return m.page("Nothing here yet. Write a spec with `/kiln:spec` in Claude Code, or file a "+
			"bug with `/kiln:bug`.", false, w-1)
	case !m.shows():
		return nil
	case m.shown.diff != nil:
		return m.shown.diff.lines
	}

	return m.page(m.shown.text, m.shown.screen, w-1)
}

// list is the h lines of the list around the selected row.
func (m model) list(h int) []line {
	all := m.listAll()
	at := max(0, slices.IndexFunc(all, func(l line) bool { return l.row != nil && l.row.key == m.key }))
	from := min(max(0, at-h/2), max(0, len(all)-h))

	return all[from:min(len(all), from+h)]
}

// listAll is each line of the list. None is drawn yet, since few of them may be shown.
func (m model) listAll() []line {
	var all []line

	part := ""

	for i := range m.rows {
		r := &m.rows[i]
		if r.part != part {
			if part != "" {
				all = append(all, line{})
			}

			part = r.part
			all = append(all, line{title: part})
		}

		all = append(all, line{row: r})
	}

	if m.find.older > 0 {
		all = append(all, line{left: m.find.older})
	}

	return all
}

// listLine draws a line of the list in w columns.
func (m model) listLine(l line, w int) string {
	switch {
	case l.row != nil:
		text := fit("  "+m.row(*l.row, w-3), w)
		if l.row.key == m.key {
			return m.highlight(m.you.Render("▌") + text[1:])
		}

		return text
	case l.left > 0:
		older := m.dim.Render(fmt.Sprintf("%d older: ", l.left))
		return fit("    "+older+m.you.Render("/")+m.dim.Render(" finds them"), w)
	case l.title == waiting:
		return fit(" "+m.you.Bold(true).Render(l.title), w)
	}

	return fit(" "+m.dim.Render(l.title), w)
}

// listSize is the room for the list.
func (m model) listSize() (w, h int) {
	h = m.bodyRows()
	if m.w >= wide {
		return m.w * 2 / 5, h
	}

	// Below a short list, the details take what is left.
	return m.w, min(len(m.listAll())+1, h/2)
}

func (m model) mark(j *kiln.JobNow) string {
	switch {
	case !j.Waits() && j.State == job.Queued:
		return m.dim.Render("○")
	case !j.Waits():
		return m.spinning()
	case j.State == job.Stuck || j.State == job.Queued || j.Live.State == rex.Failed && j.State == job.Working:
		return m.theme.bad.Render("!")
	case j.State == job.Ready:
		return m.you.Render("◆")
	}

	return m.you.Render("?")
}

func (m model) monitor(w int, r *kiln.MonitorNow) string {
	var squares strings.Builder

	ends := lookResults(m.now.Log, r.Name, strip)
	squares.WriteString(m.frame.Render(strings.Repeat("·", strip-len(ends))))

	for _, end := range ends {
		squares.WriteString(m.monitorResultStyle(end).Render("▪"))
	}

	mark, says := m.monitorResultStyle(r.Last.What).Render("●"), flat(r.Last.Note)
	switch {
	case r.Last.What == "":
		mark, says = m.dim.Render("○"), m.dim.Render("has not looked yet")
	case r.Last.What == book.Healthy:
		says = m.dim.Render("found nothing")
	}

	when := ""

	switch {
	case !r.On:
		mark, when = m.dim.Render("○"), "off"
	case r.Last.What != "":
		when = "in " + shortDuration(max(0, r.Next.Sub(m.now.At)))
	}

	nameW := min(28, w/3)

	return mark + " " + fit(flat(r.Name), nameW-strip-1) + " " + squares.String() + " " + fit(says, w-nameW-3-7) +
		fmt.Sprintf("%7s", when)
}

// monitorResultStyle is the color of how a monitor's look ended.
func (m model) monitorResultStyle(what string) lipgloss.Style {
	switch what {
	case book.Found:
		return m.found
	case book.Broken:
		return m.theme.bad
	}

	return m.good
}

// overList is whether a place on the screen is in the list.
func (m model) overList(x, y int) bool {
	w, h := m.listSize()
	return m.sheet == reportSheet && x < w && y >= headRows && y < headRows+h
}

// row draws a row in w columns: a mark, a name, what there is to say, and when.
func (m model) row(r row, w int) string {
	switch {
	case r.job != nil:
		says, live := r.job.Says()
		if live {
			says = flat(says)
		} else {
			says = m.theme.line(says, lipgloss.NewStyle())
		}

		return m.columns(w, m.mark(r.job), r.job.ID, says, whenAndCost(m.now.At.Sub(r.job.Started), r.job.USD))
	case r.tab != nil:
		mark := m.spinning()

		switch {
		case r.part == waiting:
			mark = m.you.Render("?")
		case r.tab.Idle():
			mark = m.dim.Render("○")
		}

		return m.columns(w, mark, r.tab.Name, flat(r.tab.Says()), "")
	case r.monitor != nil:
		return m.monitor(w, r.monitor)
	case r.file != "":
		return m.columns(w, m.found.Render("○"), r.file, m.dim.Render(flat(howToCount(r.file))), "")
	case r.spec != "":
		return m.columns(w, m.you.Render("+"), r.spec, m.dim.Render("⏎ builds it"), "")
	}

	mark, note := m.good.Render("✓"), r.event.Note
	if note == "" {
		// The lead of all reports, since the last may tell only of a repair. A report may have none.
		note = cmp.Or(outcomeOf(*r.event).Lead, strings.Join(r.event.Reports, "\n\n"))
	}

	if r.event.What == string(job.Dropped) {
		mark = m.dim.Render("✗")
	}

	return m.columns(w, mark, r.event.Job, m.theme.line(note, m.dim),
		whenAndCost(m.now.At.Sub(r.event.At), r.event.JobTotalUSD))
}

// scrolled is all that the details hold, the first line of it on the screen, and how many lines are there. Where not
// all fit, one row is left for the sign that says so, but not in a diff.
func (m model) scrolled() (all []string, from, room int) {
	w, room := m.detailSize()

	room -= len(m.statusRows())
	all = m.lines(w)
	if len(all) > room && (m.help || !m.showsDiff()) {
		room = max(0, room-1)
	}

	most := max(0, len(all)-room)

	switch {
	case m.help:
		from = m.helpFrom
	case m.shown.screen && !m.held:
		from = most
	default:
		from = m.from
	}

	if m.sheet != reportSheet && !m.help {
		most = max(0, len(all)-1) // a file or a match near the end can come to the top too
	}

	return all, min(from, most), room
}

// spinning marks a session at work.
func (m model) spinning() string { return m.agent.Render(spinner[m.spin%len(spinner)]) }

// statusRows is the status line of the job at work whose task is on the screen, below a rule. It has as many rows as
// its words take, but leaves half of the room to the task.
func (m model) statusRows() []string {
	if m.help || !m.shows() || m.shown.status == "" {
		return nil
	}

	w, h := m.detailSize()
	lines, room := folded(m.shown.status, w-1), h/2

	switch {
	case len(lines) < room:
		return append([]string{m.frame.Render(strings.Repeat("─", w))}, padded(lines, len(lines))...)
	case len(lines) > room && room > 0:
		lines[room-1] = ansi.Truncate(lines[room-1], w-2, "") + "…"
	}

	return padded(lines, room)
}

// tabSize is the room that a session's tab gets. It is as wide as the details, whose lines stand behind a space. A
// session draws itself anew in each other size, so neither the list nor the person's words change its height.
func (m model) tabSize() (columns, rows int) {
	w, _ := m.detailSize()
	return w - 1, m.h - headRows - footRows
}

// trouble is what went wrong, on one line.
func (m model) trouble(what string) string {
	return m.theme.bad.Render(ansi.Truncate(" "+flat(what), m.w, "…"))
}

// withList puts the list before the details: to their left, or above them.
func (m model) withList(details []string, rule string) []string {
	w, h := m.listSize()
	body := make([]string, h)
	for i := range body {
		body[i] = strings.Repeat(" ", w)
	}

	for i, l := range m.list(h) {
		body[i] = m.listLine(l, w)
	}

	if m.w < wide {
		return append(append(body, rule), details...)[:m.bodyRows()]
	}

	for i, l := range details {
		body[i] += m.frame.Render("│") + l
	}

	return body
}

// chart draws numbers as bars, the largest at full height.
func chart(numbers []float64) string {
	top := slices.Max(numbers)

	var text strings.Builder
	for _, n := range numbers {
		text.WriteRune(bars[min(int(n/max(top, 1e-9)*float64(len(bars))), len(bars)-1)])
	}

	return text.String()
}

// cutMiddle cuts text to w columns in its middle. Names may differ only at their end, and a question ends with its
// keys.
func cutMiddle(text string, w int) string {
	text = flat(text)
	over := ansi.StringWidth(text) - w
	if over <= 0 {
		return text
	}

	start := w / 2

	return ansi.Truncate(text, start, "…") + ansi.TruncateLeft(text, start+over, "")
}

// fit cuts a line to w columns, or fills it up with spaces.
func fit(text string, w int) string {
	w = max(w, 0)
	text = ansi.Truncate(text, w, "…")

	return text + strings.Repeat(" ", w-ansi.StringWidth(text))
}

// flat puts text that others wrote on one line, so that it can neither pass for a line of kiln's nor change one. It
// leaves out escape sequences, and has a space for each other control character.
func flat(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}

		return r
	}, plain.Text(text))
}

// folded breaks a text with colors into lines of w columns, and drops none of its words. No line leaves its colors on
// for what stands beside it.
func folded(text string, w int) []string {
	var lines []string

	for l := range strings.SplitSeq(strings.TrimRight(text, " \r\n"), "\n") {
		if ansi.StringWidth(l) > w {
			width := ansi.StringWidth(strings.TrimRight(ansi.Strip(l), " \r"))
			l = claude.Rule.ReplaceAllStringFunc(ansi.Truncate(l, width, ""), func(rule string) string {
				marks := []rune(rule)
				cut := min(max(0, width-w), len(marks)-1)
				width -= cut

				return string(marks[cut:])
			})

			// Wrap lets a hyphen stand past the edge.
			l = ansi.Hardwrap(lipgloss.Wrap(l, w, ""), w, true)
		}

		for part := range strings.SplitSeq(l, "\n") {
			lines = append(lines, strings.TrimRight(part, "\r")+ansi.ResetStyle)
		}
	}

	return lines
}

// padded cuts lines to h, or fills them up, and puts a space before each.
func padded(lines []string, h int) []string {
	all := make([]string, h)
	for i := range all {
		if i < len(lines) {
			all[i] = " " + lines[i]
		}
	}

	return all
}

// whenAndCost is the end of a job's row, such as "12m $3.40". It has the same width in each, so that they line up.
func whenAndCost(d time.Duration, usd float64) string {
	return fmt.Sprintf("%6s %-6s", shortDuration(d), dollars(usd))
}
