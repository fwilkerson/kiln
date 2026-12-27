package board

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	headRows = 2
	// footRows is the rule above the foot, and its first line. The words that the person writes stand below that.
	footRows = 2
	// beside is the width from which the details stand beside the list, and not below it.
	beside = 150
	// strip is how many looks of a monitor the board shows.
	strip = 12
)

var (
	spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	bars    = []rune("▁▂▃▄▅▆▇█")
	// flat puts text on one line, where neither a line break nor a tab has a width.
	flat = strings.NewReplacer("\n", " ", "\t", " ")
)

// The help, around the list of helpKeys.
const (
	helpStart = "Each job is a Claude Code session in a tab of its own, with a branch and a worktree of its own. A " +
		"session that you started in this repository yourself is here too, while it works or asks something. kiln " +
		"never closes it, and lands nothing for it."
	helpEnd = "A job waits on you when its session asks something, when its work was refused too often, when it " +
		"changes what you decide, or when a spec has landed and you have not tried it. To answer, go to its tab and " +
		"talk to it."
)

var helpKeys = [][2]string{
	{"↑ ↓", "select"},
	{"⏎", "go to the tab of the job or the session, or of a monitor's session, or build the spec"},
	{"space", "scroll the text, and b scrolls back"},
	{"m", "say something to the session, from here, or answer its question in words of your own. A question's last step takes none, and neither does a permission. esc keeps what you wrote, and m brings it back"},
	{"1-9", "answer the question that the session asks, or let it do what it asks to do"},
	{"← →", "go to another part of the question, such as on from one that takes several choices"},
	{"c", "confirm what the question marks with ❯, as ⏎ does in its tab"},
	{"a", "accept: land work that waits for you, or retire a spec whose work you tried"},
	{"x", "drop a job: close its tab, and delete its work"},
	{"r", "have a monitor look for work now"},
	{"o", "turn a monitor off or on"},
	{"q", "quit. Sessions go on without the board"},
}

// line is a line of the list: a row, the title of a part, or nothing.
type line struct {
	row   *row
	title string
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
	return mark + " " + fit(ends(name, nameW), nameW) + " " + fit(says, w-nameW-3-6) + fmt.Sprintf("%6s", when)
}

func (m model) detailSize() (w, h int) {
	listW, listH := m.listSize()
	if m.w >= beside {
		return m.w - listW - 2, listH
	}

	return m.w, max(0, m.bodyRows()-listH-1)
}

// details is the lower or the right part: what is selected, in full, or the help, from the line it is scrolled to. A
// foot says how much is left.
func (m model) details() []string {
	w, h := m.detailSize()
	all := m.lines(w, h)
	from := m.from
	if m.help {
		from = m.helpFrom
	}

	from = min(from, max(0, len(all)-h))
	shown := all[from:min(len(all), from+h)]
	if left := len(all) - from - len(shown); left > 0 && h > 1 {
		shown = append(slices.Clone(shown[:h-1]), m.dim.Render(fmt.Sprintf("↓ %d more lines: space", left+1)))
	}

	return padded(shown, h)
}

func (m model) draw() string {
	if m.w < 40 || m.h < 12 {
		return "The board needs 40 columns and 12 rows."
	}

	w, h := m.listSize()
	body := make([]string, h)
	for i := range body {
		body[i] = strings.Repeat(" ", w)
	}

	for i, l := range m.list(h) {
		body[i] = m.listLine(l, w)
	}

	rule := m.frame.Render(strings.Repeat("─", m.w))
	if m.w >= beside {
		for i, l := range m.details() {
			body[i] += m.frame.Render("│") + l
		}
	} else {
		body = append(append(body, rule), m.details()...)[:m.bodyRows()]
	}

	if m.to != nil { // the foot holds the words
		if why := m.refuses(); why != "" {
			rule = m.trouble(why)
		} else if m.bad && m.line != "" {
			rule = m.trouble(m.line)
		}
	}

	return strings.Join(slices.Concat([]string{m.head(), ""}, body, []string{rule, m.foot()}), "\n")
}

func (m model) foot() string {
	switch {
	case m.to != nil:
		return ansi.Truncate(" to "+flat.Replace(m.to.name()), m.w-2, "…") + " ›\n" + m.input.View()
	case m.sure != nil:
		return m.theme.bad.Render(ends(" "+m.sure.text, m.w))
	case m.line != "" && m.bad:
		return m.trouble(m.line)
	case m.line != "":
		return m.good.Render(ansi.Truncate(" "+m.line, m.w, "…"))
	}

	r, _ := m.selected()
	does := m.hints(r)
	if m.help {
		does = [][2]string{{"space", "scroll"}, {"b", "scroll back"}, {"any other key", "closes the help"}}
	}

	var keys []string
	for _, k := range does {
		keys = append(keys, m.you.Render(k[0])+" "+m.dim.Render(k[1]))
	}

	return ansi.Truncate(" "+strings.Join(keys, m.frame.Render(" · ")), m.w, "…")
}

// head says how the project does as a whole.
func (m model) head() string {
	left := " " + m.bold.Render(m.now.Name) + " " + m.dim.Render(m.now.Tip)
	var right []string
	if took := gates(m.now.Log, strip); len(took) > 0 {
		last := time.Duration(took[len(took)-1] * float64(time.Second)).Round(100 * time.Millisecond)
		right = append(right, m.dim.Render("gate "+last.String()+" ")+m.agent.Render(chart(took)))
	}

	if m.now.Scheduled {
		right = append(right, m.good.Render("●")+m.dim.Render(" monitors on"))
	} else {
		right = append(right, m.found.Render("○")+m.dim.Render(" monitors off: kiln on"))
	}

	if m.now.Wrong != nil {
		right = []string{m.theme.bad.Render(strings.ReplaceAll(m.now.Wrong.Error(), "\n", " "))}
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

// lines is all there is to show of the selected row, or the help, in lines of w columns. A session's screen fits
// into h of them.
func (m model) lines(w, h int) []string {
	r, ok := m.selected()
	switch {
	case m.help:
		return m.helpLines(w - 1)
	case !ok:
		return m.page("Nothing here yet. Write a spec with `/kiln:shape` in Claude Code, or file a "+
			"bug with `/kiln:bug`.", w-2)
	case m.shown.key != m.key:
		return nil
	case r.open():
		return m.screen(r, w, h)
	}

	return m.page(m.shown.text, w-2)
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

	return all
}

// listLine draws a line of the list in w columns.
func (m model) listLine(l line, w int) string {
	switch {
	case l.row != nil:
		text := fit("  "+m.row(*l.row, w-3), w)
		if l.row.key == m.key {
			return m.pick(m.you.Render("▌") + text[1:])
		}

		return text
	case l.title == waiting:
		return fit(" "+m.you.Bold(true).Render(l.title), w)
	}

	return fit(" "+m.dim.Render(l.title), w)
}

// listSize is the room for the list.
func (m model) listSize() (w, h int) {
	h = m.bodyRows()
	if m.w >= beside {
		return m.listWidth(), h
	}

	// Below a short list, the details take what is left.
	return m.w, min(len(m.listAll())+1, h/2)
}

func (m model) listWidth() int {
	if m.w >= beside {
		return m.w * 2 / 5
	}

	return m.w
}

// look_ is the color of how a monitor's look ended.
func (m model) look_(what string) lipgloss.Style {
	switch what {
	case kiln.Found:
		return m.found
	case kiln.Broken:
		return m.theme.bad
	}

	return m.good
}

func (m model) mark(j *kiln.JobNow) string {
	switch {
	case !j.Waits():
		return m.spinning()
	case j.State == kiln.Stuck || j.Live.State == rex.Failed && j.State == kiln.Working:
		return m.theme.bad.Render("!")
	case j.State == kiln.Landed:
		return m.good.Render("✓")
	case j.State == kiln.Ready:
		return m.you.Render("◆")
	}

	return m.you.Render("?")
}

func (m model) monitor(w int, r *kiln.MonitorNow) string {
	var squares strings.Builder
	ends := looks(m.now.Log, r.Name, strip)
	squares.WriteString(m.frame.Render(strings.Repeat("·", strip-len(ends))))
	for _, end := range ends {
		squares.WriteString(m.look_(end).Render("▪"))
	}

	mark, says := m.look_(r.Last.What).Render("●"), r.Last.Note
	switch {
	case r.Off:
		mark, says = m.dim.Render("○"), m.dim.Render("off")
	case r.Last.What == "":
		mark, says = m.dim.Render("○"), m.dim.Render("has not looked yet")
	case r.Last.What == kiln.Healthy:
		says = m.dim.Render("found nothing")
	}

	first, _, _ := strings.Cut(says, "\n")
	when := ""
	if left := r.Next.Sub(m.now.At); !r.Off && m.now.Scheduled && r.Last.What != "" {
		when = "in " + brief(max(0, left))
	}

	nameW := min(28, w/3)
	return mark + " " + fit(r.Name, nameW-strip-1) + " " + squares.String() + " " + fit(first, w-nameW-3-7) +
		fmt.Sprintf("%7s", when)
}

// overList is whether a place on the screen is in the list.
func (m model) overList(x, y int) bool {
	w, h := m.listSize()
	return x < w && y >= headRows && y < headRows+h
}

// row draws a row in w columns: a mark, a name, what there is to say, and when.
func (m model) row(r row, w int) string {
	switch {
	case r.job != nil:
		says, live := r.job.Says()
		if !live {
			says = m.theme.line(says, lipgloss.NewStyle())
		}

		return m.columns(w, m.mark(r.job), r.job.ID, says, brief(m.now.At.Sub(r.job.Started)))
	case r.tab != nil:
		mark := m.spinning()
		if r.part == waiting {
			mark = m.you.Render("?")
		}

		return m.columns(w, mark, r.tab.Name, r.tab.Says(), "")
	case r.monitor != nil:
		return m.monitor(w, r.monitor)
	case r.file != "":
		return m.columns(w, m.found.Render("○"), r.file, m.dim.Render(uncounted(r.file)), "")
	case r.spec != "":
		return m.columns(w, m.you.Render("+"), r.spec, m.dim.Render("⏎ builds it"), "")
	}

	mark, note := m.good.Render("✓"), r.event.Note
	if r.event.What == kiln.Dropped {
		mark = m.dim.Render("✗")
	}

	if r.event.What == kiln.Accepted {
		note = "accepted"
	}

	return m.columns(w, mark, r.event.Job, m.theme.line(note, m.dim), brief(m.now.At.Sub(r.event.At)))
}

// screen is the end of a session's screen, which has colors of its own. Above it stands what the session or kiln said
// last, once it stopped.
func (m model) screen(r row, w, h int) []string {
	var note []string
	if j := r.job; j != nil && j.State != kiln.Working && j.Report() != "" {
		note = m.page(j.Report(), w-2)
		note = append(slices.Clone(note[:min(len(note), h/3)]), "")
	}

	// Only these lines are cut to the width, since a tab may hold thousands above them.
	lines := strings.Split(strings.TrimRight(m.shown.text, " \n"), "\n")
	for _, l := range lines[min(max(0, len(lines)-h+len(note)), len(lines)):] {
		note = append(note, ansi.Truncate(strings.TrimRight(l, "\r"), w-1, "")+ansi.ResetStyle)
	}

	return note
}

// spinning marks a session at work.
func (m model) spinning() string { return m.agent.Render(spinner[m.spin%len(spinner)]) }

// trouble is what went wrong, on one line.
func (m model) trouble(what string) string {
	return m.theme.bad.Render(ansi.Truncate(" "+strings.ReplaceAll(what, "\n", " "), m.w, "…"))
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

// ends cuts text to w columns in its middle. Names may differ only at their end, and a question ends with its keys.
func ends(text string, w int) string {
	text = flat.Replace(text)
	over := ansi.StringWidth(text) - w
	if over <= 0 {
		return text
	}

	start := w / 2
	return ansi.Truncate(text, start, "…") + ansi.TruncateLeft(text, start+over, "")
}

// fit cuts text to w columns, or fills it up with spaces.
func fit(text string, w int) string {
	w = max(w, 0)
	text = ansi.Truncate(flat.Replace(text), w, "…")
	return text + strings.Repeat(" ", w-ansi.StringWidth(text))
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
