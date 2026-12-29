package board

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// matches is where a text has what the person looks for.
type matches struct {
	starts []int                    // the line on which each match begins
	marks  map[int][]lipgloss.Range // what to mark on each line
}

// search is what the person looks for in the diff or the spec that they read.
type search struct {
	input textinput.Model
	on    bool
	// typing is whether each key goes to input. After return, the keys act on the text again. Where the text went while
	// the person typed, on is false, and the rest of their words goes nowhere. On the list, each letter is a command.
	typing bool
	was    int // the first line that was shown as the search began
	found  matches
}

// endSearch leaves the text as it is without a search.
func (m model) endSearch() model {
	m.search = search{}
	return m
}

// findMatches finds what the person looks for in the text as it is drawn now.
func (m model) findMatches() model {
	if !m.search.on {
		return m
	}

	text := m
	text.help = false // it may be shown over the text

	lines := text.lines(m.w)
	goesOn := func(int) (int, string) { return 0, " " } // Markdown is broken at spaces

	if m.showsDiff() {
		places := m.shown.diff.places
		goesOn = func(line int) (int, string) {
			if line == 0 || places[line] != places[line-1] {
				return 0, "\n"
			}

			// The first part of a folded line says how far the others are indented.
			first := line
			for first > 0 && places[first-1] == places[line] {
				first--
			}

			return textColumn(lines[first], m.w-1), ""
		}
	}

	m.search.found = findIn(lines, goesOn, m.search.input.Value(), m.found.Reverse(true))

	return m
}

// nextStop goes to the next match, or the previous one where by is -1. Without a search, that is the next change or
// file of the diff.
func (m model) nextStop(by int) model {
	var stops []int

	switch {
	case m.search.on:
		stops = m.search.found.starts
	case m.showsDiff():
		stops = m.shown.diff.stops
	}

	_, from, _ := m.scrolled()

	if by < 0 {
		stops = slices.Clone(stops)
		slices.Reverse(stops)
	}

	at := slices.IndexFunc(stops, func(line int) bool { return (line-from)*by > 0 })
	if at < 0 {
		return m
	}

	if m.from = stops[at]; m.showsPanel() {
		m.panel.pick = m.shown.diff.fileAt(m.from)
	}

	return m
}

// searchText has the person type what they look for in the text.
func (m model) searchText() (tea.Model, tea.Cmd) {
	input := textinput.New()
	input.Prompt = ""
	input.SetStyles(textinput.Styles{Cursor: input.Styles().Cursor})

	_, from, _ := m.scrolled()
	m.panel.open = false
	m.search = search{input: input, on: true, typing: true, was: from}

	return m, m.search.input.Focus()
}

// typeSearch edits what the person looks for in the text.
func (m model) typeSearch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.search.on {
			m.from = m.search.was
		}

		return m.endSearch(), nil
	case "enter":
		if m.search.typing = false; m.search.input.Value() == "" {
			m = m.endSearch()
		}

		return m, nil
	}

	return m.updateSearch(msg)
}

// updateSearch has the input take a message, such as a key or what the person pastes. The text goes to the first match
// from where the search began, or else to the first of all.
func (m model) updateSearch(msg tea.Msg) (tea.Model, tea.Cmd) {
	if !m.search.on {
		return m, nil
	}

	was := m.search.input.Value()

	var cmd tea.Cmd
	if m.search.input, cmd = m.search.input.Update(msg); m.search.input.Value() == was {
		return m, cmd
	}

	m = m.findMatches()
	m.from = m.search.was

	if starts := m.search.found.starts; len(starts) > 0 {
		m.from = starts[max(0, slices.IndexFunc(starts, func(line int) bool { return line >= m.search.was }))]
	}

	return m, cmd
}

// line says what the person looks for, and how often the text has it. It takes at most w columns.
func (s search) line(t theme, w int) string {
	words := t.you.Render(cutMiddle(s.input.Value(), w/2))
	if s.typing {
		words = s.input.View()
	}

	says := " type a word"
	if s.input.Value() != "" {
		says = fmt.Sprintf(" · %d found · esc ends the search", len(s.found.starts))
	}

	return ansi.Truncate(t.you.Render(" / ")+words+t.dim.Render(says), w, "…")
}

// findIn finds words in lines with colors. Case counts only where the words hold a capital. A match may go on from one
// line to the next. goesOn says how: how many columns are no part of the text there, and what the break stands for.
func findIn(lines []string, goesOn func(line int) (skip int, gap string), words string, mark lipgloss.Style) matches {
	found := matches{marks: map[int][]lipgloss.Range{}}
	if words == "" {
		return found
	}

	small := func(text string) string { return strings.Map(unicode.ToLower, text) }
	if strings.ContainsFunc(words, unicode.IsUpper) {
		small = func(text string) string { return text }
	}

	words = small(words)

	var (
		all    strings.Builder
		starts = make([]int, len(lines)) // where each line starts in all
		skips  = make([]int, len(lines)) // how many columns of it all leaves out
		texts  = make([]string, len(lines))
	)

	for i, l := range lines {
		skip, gap := goesOn(i)
		skips[i] = skip

		text := ansi.TruncateLeft(small(ansi.Strip(l)), skip, "")
		if gap == " " {
			bare := strings.TrimLeft(text, " ")
			skips[i], text = skip+len(text)-len(bare), strings.TrimRight(bare, " ")
		}

		all.WriteString(gap)
		starts[i], texts[i] = all.Len(), text
		all.WriteString(text)
	}

	text := all.String()

	for from := 0; ; {
		at := strings.Index(text[from:], words)
		if at < 0 {
			return found
		}

		from += at
		end := from + len(words)

		// The last line that starts at or before the match. The match may begin in the gap after it.
		line, exact := slices.BinarySearch(starts, from)
		if !exact {
			line--
		}

		for first := true; line < len(lines) && starts[line] < end; line++ {
			left, right := max(0, from-starts[line]), min(len(texts[line]), end-starts[line])
			if left >= right {
				continue
			}

			if first {
				found.starts, first = append(found.starts, line), false
			}

			before := skips[line] + ansi.StringWidth(texts[line][:left])
			found.marks[line] = append(found.marks[line],
				lipgloss.NewRange(before, before+ansi.StringWidth(texts[line][left:right]), mark))
		}

		from = end
	}
}
