package board

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// click selects the row under the pointer. A click on the selected row does what return does.
func (m model) click(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	r, _ := m.selected()
	if _, why := m.saw(picks, r); why != "" {
		return m.refused(why), nil
	}

	if file, over := m.overPanel(msg.X, msg.Y); over {
		if file >= 0 {
			m = m.pickFile(file)
		}

		return m, nil
	}

	_, h := m.listSize()
	lines := m.list(h)
	if y := msg.Y - headRows; m.overList(msg.X, msg.Y) && y < len(lines) && lines[y].row != nil {
		if lines[y].row.key == m.key {
			return m.enter()
		}

		return m.choose(lines[y].row.key)
	}

	return m, nil
}

// diffHints are the keys for the diff, for the foot of the board.
func (m model) diffHints(r row) [][2]string {
	if m.panel.open {
		return [][2]string{{"↑ ↓", "pick a file"}, {"⏎ e", "read it"}, {"q", "back to where you were"}}
	}

	keys := [][2]string{{"e", "files"}, {"d u", "half a page"}, {"n N", "next and previous change"}}
	if r.ready() {
		keys = append(keys, [2]string{"a", "accept"})
	}

	return append(keys, [2]string{"q", "back"})
}

// enter does what a person most likely wants of the selected row. Where the row leads to no tab, it says so.
func (m model) enter() (tea.Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok {
		return m, nil
	}

	if j := m.leads(r); j != nil {
		r = row{job: j}
	}

	id, name := r.session()
	switch {
	case id != "":
		return m.act("went to "+name, func() error { return m.repo.Focus(m.ctx, id) })
	case r.monitor != nil:
		m.line, m.bad = r.monitor.Name+" has no session at work. r has it look for work now", true
	case r.event != nil:
		m.line, m.bad = "the tab of "+r.event.Job+" is closed. space scrolls through what it did", true
	case r.file != "":
		m.line, m.bad = r.file+": "+howToCount(r.file), true
	case r.spec != "":
		return m.act("started a session on "+r.spec, func() error {
			_, err := m.repo.Build(m.ctx, r.spec, kiln.Order{})
			return err
		})
	}

	return m, nil
}

// goToCoordinator goes to the coordinator's tab, whatever row is selected.
func (m model) goToCoordinator() (tea.Model, tea.Cmd) {
	for _, t := range m.now.Tabs {
		if t.Coordinates {
			return m.act("went to "+t.Name, func() error { return m.repo.Focus(m.ctx, t.Block) })
		}
	}

	m.line, m.bad = "no coordinator is open. kiln coordinate starts one", true

	return m, nil
}

// hints are the keys that do something with a row, for the foot of the board.
func (m model) hints(r row) [][2]string {
	var keys [][2]string

	add := func(key, what string) { keys = append(keys, [2]string{key, what}) }

	switch kind, goes := r.asks(), "go to its tab"; {
	case r.job != nil && r.job.State == job.Queued:
		add("x", "drop")
	case r.ready(): // all fits into 80 columns
		if m.sheet != reportSheet {
			add("d u", "half a page")
			add("/", "search")
		}

		add("a", "accept")

		for _, p := range r.sheets() {
			if p.is != m.sheet {
				add(p.key, p.name)
			}
		}

		if m.drafts[r.key].words != "" {
			add("m", "your words")
		} else {
			add("m", "message")
		}

		if m.sheet == reportSheet {
			add("⏎", "its tab")
			add("x", "drop")
		}
	case r.job != nil || r.tab != nil:
		if kind == rex.Question {
			goes = "its tab" // so that all fits into 80 columns
		}

		if m.sheet != reportSheet {
			add("d u", "half a page")
			add("/", "search")
		}

		words := "" // a permission takes none, and neither does a question's last step

		switch {
		case m.lastStep(r):
			add("1", "submit")
			add("←", "a part, where m takes words")
		case kind == rex.Question:
			add("1-9", "answer")
			add("← →", "parts")
			add("c", "confirm")

			words = "words"
		case kind != "":
			add("1-9", "answer")
		default:
			words = "message it"
		}

		if m.drafts[r.key].words != "" {
			words = "your words"
		}

		if words != "" {
			add("m", words)
		}

		if m.sheet != reportSheet {
			break
		}

		add("⏎", goes)

		for _, p := range r.sheets() {
			add(p.key, p.name)
		}

		if r.job != nil {
			add("x", "drop")
		}
	case r.monitor != nil:
		if m.leads(r) != nil {
			add("⏎", "go to its session")
		}

		add("r", "look now")

		if r.monitor.On {
			add("o", "turn off")
		} else {
			add("o", "turn on")
		}
	case r.spec != "":
		add("⏎", "build it")
	case r.event != nil && m.leads(r) != nil:
		add("⏎", "go to its tab")
	}

	if r.event != nil && r.whyNoDiff() == "" {
		add("e", "diff")
	}

	if r.job == nil && r.tab == nil { // else there may be no room for it in 80 columns
		add("/", "find")
	}

	leaves := "quit"
	if m.sheet != reportSheet {
		leaves = "back"
	}

	return append(keys, [2]string{"?", "help"}, [2]string{"q", leaves})
}

// lastStep is whether the selected row's session shows the last step of a question.
func (m model) lastStep(r row) bool { return m.submits && m.upToDate() && r.asks() == rex.Question }

// leads returns the job whose tab a row leads to, or nil. For a monitor, that is its first job at work, or
// else its first that waits.
func (m model) leads(r row) *kiln.JobNow {
	found := r.job

	for i := range m.now.Jobs {
		j := &m.now.Jobs[i]
		switch {
		case r.monitor != nil && !j.Spec && j.From == r.monitor.Name && !j.Over() && j.State != job.Queued:
			if j.State == job.Working {
				return j
			} else if found == nil {
				found = j
			}
		// A later job may have the same ID.
		case r.event != nil && j.ID == r.event.Job && !j.Started.After(r.event.At) && j.Open:
			return j
		}
	}

	return found
}

// press takes a key. One that was meant for a row which just left goes to no other row, and does nothing.
func (m model) press(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.to == nil && !m.find.typing && !m.search.typing && m.bad {
		m.line, m.bad = "", false // the person had the time to read what went wrong
	}

	switch {
	case key == "ctrl+c":
		return m, tea.Quit
	case m.to != nil:
		return m.typeMessage(msg)
	case m.find.typing:
		return m.typeFind(msg)
	case m.search.typing:
		return m.typeSearch(msg)
	case key == "/" && m.sheet != reportSheet:
		m = m.closeHelp()
		m.sure, m.line = nil, ""

		return m.searchText()
	case key == "/": // what follows is words, whatever the board shows
		return m.findRows()
	case key == "m":
		if gone := m.unnoticed(m.moved); gone != nil { // what follows is words all the same
			return m.write(*gone)
		}

		if r, ok := m.selected(); ok {
			return m.write(r)
		}

		return m, nil
	case m.sure != nil:
		do := m.sure.yes
		m.sure, m.line = nil, ""
		if key == "y" {
			m.line = "…"
			return m, do
		}

		return m, nil
	}

	r, ok := m.selected()
	if _, why := m.saw(picks, r); why != "" {
		return m.refused(why), nil
	}

	switch key {
	case "pgdown", "space", "f", "pgup", "b", "d", "u":
		return m.scrollPages(key), nil
	}

	if m.help {
		return m.closeHelp(), nil
	}

	if m.showsPanel() {
		if next, ok := m.pressPanel(msg); ok {
			return next, nil
		}
	}

	if m.sheet != reportSheet {
		if next, ok := m.pressSheet(key); ok {
			return next.refresh()
		}
	}

	switch key {
	case "esc":
		if m.find.wants() != "" {
			return m.clearFind()
		}

		return m, nil
	case "q":
		return m, tea.Quit
	case "?":
		m.help, m.helpFrom = true, 0
	case "down", "j":
		return m.move(1)
	case "up", "k":
		return m.move(-1)
	case "g", "home":
		return m.move(-len(m.rows))
	case "G", "end":
		return m.move(len(m.rows))
	case "enter":
		return m.enter()
	case "C":
		return m.goToCoordinator()
	default:
		if !ok {
			return m, nil
		}

		for _, p := range r.sheets() {
			if p.key == key {
				return m.turn(p.is).refresh()
			}
		}

		if key == "e" {
			return m.refused(r.whyNoDiff()), nil
		}

		if _, why := m.saw(judges, r); why != "" {
			return m.refused(why), nil
		}

		switch id, _ := r.session(); {
		case r.job != nil && (key == "a" || key == "x"):
			return m.pressJob(key, r)
		case id != "":
			return m.pressSession(key, r)
		case r.monitor != nil:
			return m.pressMonitor(key, r.monitor)
		}
	}

	return m, nil
}

// pressJob takes a key that ends the job of the selected row. It ends the job as the text on the screen shows it, and
// the [Repo] refuses where that one changed since.
func (m model) pressJob(key string, r row) (tea.Model, tea.Cmd) {
	if key == "a" && !r.ready() {
		return m, nil
	}

	seen, why := m.saw(closes, r)
	if why != "" {
		return m.refused(why), nil
	}

	j := seen.of.job

	switch key {
	case "a":
		return m.act("accepted "+j.ID, func() error { return m.repo.Accept(m.ctx, j.Facts) })
	case "x":
		m.sure = &question{
			text: fmt.Sprintf("Close the tab of %s, and delete its work? y/n", j.ID),
			yes:  func() tea.Msg { return did{what: "dropped " + j.ID, err: m.repo.Drop(m.ctx, j.Facts)} },
		}
	}

	return m, nil
}

func (m model) pressMonitor(key string, w *kiln.MonitorNow) (tea.Model, tea.Cmd) {
	switch key {
	case "r":
		m.line, m.bad = w.Name+" looks …", false

		return m, func() tea.Msg {
			found, err := m.repo.Run(m.ctx, w.Name)
			return did{what: fmt.Sprintf("%s: %s %s", w.Name, found.What, found.Note), err: err}
		}
	case "o":
		if w.On {
			return m.act("turned off "+w.Name, func() error { return m.repo.Off(m.ctx, w.Name) })
		}

		return m.act("turned on "+w.Name, func() error { return m.repo.On(m.ctx, w.Name) })
	}

	return m, nil
}

// pressSession takes a key that answers a session, be it a job's or not.
func (m model) pressSession(key string, r row) (tea.Model, tea.Cmd) {
	answer := r.answerKey(key)
	if answer == "" {
		return m, nil
	}

	seen, why := m.saw(answers, r)
	if why != "" {
		return m.refused(why), nil
	}

	// The session's screen shows what the key did. The foot goes on naming the keys, since more parts may follow.
	m.line = ""
	id, _ := r.session()

	return m.send(sending{to: r, do: func() did {
		return did{err: m.repo.Press(m.ctx, id, answer, seen.of.live(), seen.text)}
	}})
}

// pressSheet takes a key that moves the person in the diff or the spec, or closes it. ok is false for any other key.
func (m model) pressSheet(key string) (next model, ok bool) {
	switch key {
	case "esc":
		if m.search.on {
			return m.endSearch(), true
		}

		return m.closeSheet(), true
	case "q":
		return m.closeSheet(), true
	case "e":
		if m.sheet != diffSheet {
			return m, false
		}

		if m.showsDiff() {
			_, from, _ := m.scrolled()
			m.panel = panel{open: true, pick: m.shown.diff.fileAt(from), was: from}
		}

		return m, true
	case "n":
		return m.nextStop(1), true
	case "N":
		return m.nextStop(-1), true
	case "down", "j", "enter":
		return m.scroll(1), true
	case "up", "k":
		return m.scroll(-1), true
	case "g", "home":
		return m.scroll(-m.from), true
	case "G", "end":
		return m.scroll(len(m.lines(m.w))), true
	}

	return m, false
}

// refused says at the foot why nothing was done.
func (m model) refused(why string) model {
	m.line, m.bad = why, true
	return m
}

// refuses says why the row that the person writes to takes no words now, or "".
func (m model) refuses() string {
	at := slices.IndexFunc(m.rows, func(r row) bool { return r.key == m.to.key })
	if at < 0 {
		return m.to.name() + " left the board, so nobody gets your words. esc leaves the line"
	}

	r := m.rows[at]
	switch id, name := r.session(); {
	case id == "":
		return name + " is no session, and takes no words. esc leaves the line"
	case r.job != nil && r.job.State == job.Queued:
		return name + " has no session yet, and takes no words. esc leaves the line"
	case r.asks() == rex.Permission:
		return name + " asks for a permission, which takes no words. esc keeps them for m, and 1-9 answers it"
	case r.key == m.key && m.lastStep(r):
		return "this step takes no words. esc keeps them for m, 1 submits, and ← goes back to a part that takes them"
	}

	_, why := m.saw(tells, r)

	return why
}

// scrollPages scrolls the text by as much as is on the screen, or by half of that.
func (m model) scrollPages(key string) model {
	_, _, room := m.scrolled()

	switch key {
	case "d":
		return m.scroll(max(1, room/2))
	case "u":
		return m.scroll(-max(1, room/2))
	case "pgup", "b":
		return m.scroll(-max(1, room))
	}

	return m.scroll(max(1, room))
}

// typeMessage edits the message that the person writes. Words stay on the line until they can be sent, or esc keeps
// them.
func (m model) typeMessage(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	to, words := *m.to, m.input.Value()
	enter := msg.String() == "enter"
	switch {
	case msg.String() == "esc", enter && strings.TrimSpace(words) == "":
		m.to = nil
		if !m.bad { // else the person may not have read it, behind why the line took no words
			m.line = ""
		}

		return m.keep(draft{to: to, words: words}), nil
	case enter && m.refuses() != "":
		return m, nil // the board says why above the line
	case enter:
		r := m.rows[slices.IndexFunc(m.rows, func(r row) bool { return r.key == to.key })]

		id, name := r.session()
		what := "told " + name
		if r.asks() != "" {
			what = "" // as after a key that answers
		}

		seen, _ := m.saw(tells, r) // refuses asked it whether they may go
		m.to, m.line, m.bad = nil, "…", false

		return m.send(sending{to: r, words: words, do: func() did {
			return did{what: what, err: m.repo.Reply(m.ctx, id, words, seen.of.live(), seen.text)}
		}})
	}

	var cmd tea.Cmd

	m.input, cmd = m.input.Update(msg)

	return m, cmd
}

// write has the person write words to the session of a row. It starts from those that were not sent there.
func (m model) write(r row) (tea.Model, tea.Cmd) {
	m = m.closeHelp()
	m.to, m.sure, m.line = &r, nil, ""
	m.input.SetValue(m.drafts[r.key].words)
	m.drafts = maps.Clone(m.drafts)
	delete(m.drafts, r.key)
	m = m.listed()

	focus := m.input.Focus()
	m = m.sizeInput()
	if m.key != r.key && slices.ContainsFunc(m.rows, func(is row) bool { return is.key == r.key }) {
		m.selection = selection{key: r.key} // it is back, so no other row takes its place
	}

	m, read := m.refresh()

	return m, tea.Batch(focus, read)
}
