package board

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// recent is how many of the jobs that are over the list holds while the person looks for nothing.
const recent = 25

// find is what the person looks for, and how much of the list has it.
type find struct {
	input  textinput.Model
	typing bool // whether each key goes to input. After return, the keys act on the rows again.
	hits   int  // how many rows have it
	older  int  // how many jobs that are over the list leaves out, while the person looks for nothing
}

// has returns whether what the person looks for is in one of a row's names. Case does not count.
func (f find) has() func(names []string) bool {
	want := strings.ToLower(f.wants())

	return func(names []string) bool {
		return slices.ContainsFunc(names, func(name string) bool {
			return strings.Contains(strings.ToLower(name), want)
		})
	}
}

// line says what the list is cut down to, or "" where it is not. It takes at most w columns.
func (f find) line(t theme, w int) string {
	words := t.you.Render(cutMiddle(f.wants(), w/2))
	if f.typing {
		words = f.input.View()
	}

	says := fmt.Sprintf(" · %d found · esc shows all", f.hits)
	switch {
	case f.wants() == "" && !f.typing:
		return ""
	case f.wants() == "":
		says = " type a part of a name, or spec, bug or a monitor"
	}

	return ansi.Truncate(t.you.Render(" / ")+words+t.dim.Render(says), w, "…")
}

// wants is what the person looks for, or "".
func (f find) wants() string { return strings.TrimSpace(f.input.Value()) }

// clearFind has the list hold everything again.
func (m model) clearFind() (tea.Model, tea.Cmd) {
	m.find.input.Reset()
	m.find.typing = false

	return m.sift()
}

// listed fills m.rows with what the list holds now, and counts what the search found. Three stay whatever the person
// looks for: what waits on them, the row that they write to, and the one that is selected. The last may have waited
// until they answered it.
func (m model) listed() model {
	m.rows, m.find.hits, m.find.older = nil, 0, 0
	has := m.find.has()
	for _, r := range m.currentRows() {
		found := has(r.names())
		if found {
			m.find.hits++
		}

		if found || r.part == waiting || r.key == m.key || m.to != nil && m.to.key == r.key {
			m.rows = append(m.rows, r)
		}
	}

	for i := range m.ends {
		e := &m.ends[i]
		if m.find.wants() == "" && i == recent {
			m.find.older = len(m.ends) - recent
			break
		}

		if has([]string{e.Job, e.From, e.Kind}) {
			m.find.hits++
			m.rows = append(m.rows, row{part: past, key: endKey(*e), event: e})
		}
	}

	return m
}

// search has the person type what they look for. It goes on from what they looked for before.
func (m model) search() (tea.Model, tea.Cmd) {
	m = m.closeHelp()
	m.sure, m.line, m.find.typing = nil, "", true
	if m.sheet != reportSheet {
		m = m.turn(reportSheet) // which leaves room for the list
	}

	focus := m.find.input.Focus()
	m, read := m.refresh()

	return m, tea.Batch(focus, read)
}

// sift lists what has what the person looks for. Where the selected row does not, the first that does is selected.
func (m model) sift() (model, tea.Cmd) {
	key := m.key
	m.key = "" // or listed would keep that row

	m = m.listed()
	has := m.find.has()
	if slices.ContainsFunc(m.rows, func(r row) bool { return r.key == key && has(r.names()) }) {
		m.key = key
		return m.refresh()
	}

	first := slices.IndexFunc(m.rows, func(r row) bool { return has(r.names()) })
	m.selection = selection{}
	if len(m.rows) > 0 {
		m.key = m.rows[max(0, first)].key // without any, what waits on the person is all there is
	}

	return m.refresh()
}

// typeFind edits what the person looks for. The keys that no text takes go on moving the selection and its text.
func (m model) typeFind(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return m.clearFind()
	case "enter":
		m.find.typing = false
		return m, nil
	case "down":
		return m.move(1)
	case "up":
		return m.move(-1)
	case "pgdown", "pgup":
		return m.scrollPage(msg.String()), nil
	}

	return m.updateFind(msg)
}

// updateFind has the input take a message, such as a key or what the person pastes.
func (m model) updateFind(msg tea.Msg) (tea.Model, tea.Cmd) {
	was := m.find.wants()

	var cmd, read tea.Cmd
	if m.find.input, cmd = m.find.input.Update(msg); m.find.wants() != was {
		m, read = m.sift()
	}

	return m, tea.Batch(cmd, read)
}
