package board

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// click selects the row under the pointer. A click on the selected row does what return does.
func (m model) click(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if r := m.unnoticed(m.moved); r != nil {
		return m.tooSoon(r), nil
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
		m.line, m.bad = r.file+": "+uncounted(r.file), true
	case r.spec != "":
		return m.act("started a session on "+r.spec, func() error {
			_, err := m.repo.Build(m.ctx, r.spec)
			return err
		})
	}

	return m, nil
}

// hints are the keys that do something with a row, for the foot of the board.
func (m model) hints(r row) [][2]string {
	var keys [][2]string
	add := func(key, what string) { keys = append(keys, [2]string{key, what}) }
	switch kind, goes := r.asks(), "go to its tab"; {
	case r.ready(): // all fits into 80 columns
		if m.sheet != reportSheet {
			add("↑ ↓", "scroll")
			add("esc", "back")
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

		add("⏎", goes)
		if r.job == nil {
			break
		}

		add("x", "drop")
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

	if r.job == nil && r.tab == nil { // else there may be no room for it in 80 columns
		add("/", "find")
	}

	return append(keys, [2]string{"?", "help"}, [2]string{"q", "quit"})
}

// lastStep is whether the selected row's session shows the last step of a question.
func (m model) lastStep(r row) bool { return m.submits && m.stands() && r.asks() == rex.Question }

// leads returns the job whose tab a row leads to, or nil. For a monitor, that is its first job at work, or
// else its first that waits.
func (m model) leads(r row) *kiln.JobNow {
	found := r.job
	for i := range m.now.Jobs {
		j := &m.now.Jobs[i]
		switch {
		case r.monitor != nil && !j.Spec && j.From == r.monitor.Name && !j.Over():
			if j.State == kiln.Working {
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

// leaf scrolls the text by as much as is on the screen.
func (m model) leaf(key string) model {
	_, _, room := m.scrolled()
	by := max(1, room)
	if key == "pgup" || key == "b" {
		by = -by
	}

	return m.scroll(by)
}

// paging takes a key that moves a text which has all the room, or leaves it. ok is false for any other key.
func (m model) paging(key string) (next model, ok bool) {
	switch key {
	case "esc":
		return m.turn(reportSheet), true
	case "down", "j":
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

// press takes a key. One that was meant for a row which just left goes to no other row, and does nothing.
func (m model) press(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.to == nil && !m.find.typing && m.bad {
		m.line, m.bad = "", false // the person had the time to read what went wrong
	}

	gone := m.unnoticed(m.moved)
	switch {
	case key == "ctrl+c":
		return m, tea.Quit
	case m.to != nil:
		return m.type_(msg)
	case m.find.typing:
		return m.typeFind(msg)
	case key == "/": // what follows is words, whatever the board shows
		return m.search()
	case key == "m":
		if gone != nil { // what follows is words all the same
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
	case gone != nil:
		return m.tooSoon(gone), nil
	}

	switch key {
	case "pgdown", "space", "pgup", "b":
		return m.leaf(key), nil
	}

	if m.help {
		m.help = false
		return m, nil
	}

	if m.sheet != reportSheet {
		if next, ok := m.paging(key); ok {
			return next.refresh()
		}
	}

	switch key {
	case "esc":
		if m.find.wants() != "" {
			return m.all()
		}

		return m, tea.Quit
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
	default:
		r, ok := m.selected()
		if !ok {
			return m, nil
		}

		for _, p := range r.sheets() {
			if p.key == key {
				return m.turn(p.is).refresh()
			}
		}

		if gone = m.unnoticed(m.came); gone != nil { // these keys answer the text
			return m.tooSoon(gone), nil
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

	j := m.shown.of.job // nil where a tab stood in for the job, as in kept
	if j == nil || !m.shows() {
		m.line, m.bad = "nothing was done, since the text of "+r.name()+" is not on the screen yet: look again", true
		return m, nil
	}

	switch key {
	case "a":
		return m.act("accepted "+j.ID, func() error { return m.repo.Accept(m.ctx, j.Job) })
	case "x":
		m.sure = &question{
			text: fmt.Sprintf("Close the tab of %s, and delete its work? y/n", j.ID),
			yes:  func() tea.Msg { return did{what: "dropped " + j.ID, err: m.repo.Drop(m.ctx, j.Job)} },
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
	answer := r.answers(key)
	if answer == "" {
		return m, nil
	}

	id, name := r.session()
	if !m.stands() {
		m.line, m.bad = "the key was not sent, since "+name+" moved on from what the board shows: look again", true
		return m, nil
	}

	// The session's screen shows what the key did. The foot goes on naming the keys, since more parts may follow.
	m.line = ""
	return m.send(sending{draft: draft{to: r}, do: func() did {
		return did{err: m.repo.Press(m.ctx, id, answer, m.shown.of.live(), m.shown.text)}
	}})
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
	case r.asks() == rex.Permission:
		return name + " asks for a permission, which takes no words. esc keeps them for m, and 1-9 answers it"
	case r.key == m.key && m.lastStep(r):
		return "this step takes no words. esc keeps them for m, 1 submits, and ← goes back to a part that takes them"
	}

	return ""
}

// tooSoon says why a key or a click did nothing, right after a row left the board.
func (m model) tooSoon(left *row) model {
	m.line, m.bad = "nothing was done, since "+left.name()+" just left the board: look again", true
	return m
}

// type_ edits the message that the person writes. Words stay on the line until they can be sent, or esc keeps them.
func (m model) type_(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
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

		m.to, m.line, m.bad = nil, "…", false
		return m.send(sending{draft: draft{to: r, words: words}, do: func() did {
			return did{what: what, err: m.repo.Say(m.ctx, id, words)}
		}})
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// write has the person write words to the session of a row. It starts from those that were not sent there.
func (m model) write(r row) (tea.Model, tea.Cmd) {
	m.to, m.sure, m.help, m.line = &r, nil, false, ""
	m.input.SetValue(m.drafts[r.key].words)
	m.drafts = maps.Clone(m.drafts)
	delete(m.drafts, r.key)
	m = m.listed()
	focus := m.input.Focus()
	m = m.roomy()
	if m.key != r.key && slices.ContainsFunc(m.rows, func(is row) bool { return is.key == r.key }) {
		m.selection = selection{key: r.key} // it is back, so no other row takes its place
	}

	m, read := m.refresh()
	return m, tea.Batch(focus, read)
}
