package board

import (
	"fmt"
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// panelWide is the room for a file's name and its counts in the panel. The frame takes four columns more.
const panelWide = 46

// panel is the list of a diff's files, which floats over it.
type panel struct {
	open bool
	pick int // the file that is picked
	was  int // the first line of the diff that was shown as the panel opened
}

// panelLine is a line of the panel: a folder, or a file.
type panelLine struct {
	text string
	file int // or -1 for a folder
}

// drawPanel draws the panel for a screen of w columns and h rows. files names the file on each row, or is -1.
func (m model) drawPanel(w, h int) (rows []string, files []int) {
	wide := min(panelWide, w-6)
	all := m.panelLines(wide)
	picked := slices.IndexFunc(all, func(l panelLine) bool { return l.file == m.panel.pick })
	room := max(0, min(len(all), h-2))
	from := min(max(0, picked-room/2), len(all)-room)

	title := fmt.Sprintf(" Files %d of %d ", m.panel.pick+1, len(m.shown.diff.files))
	rows = append(rows, m.you.Render("╭─"+title+strings.Repeat("─", max(0, wide+1-ansi.StringWidth(title)))+"╮"))
	files = append(files, -1)

	edge := m.you.Render("│")

	for _, l := range all[from : from+room] {
		text := fit(l.text, wide+1)
		if l.file == m.panel.pick {
			text = m.highlight(m.bold.Render(ansi.Strip(text)))
		}

		rows, files = append(rows, edge+" "+text+edge), append(files, l.file)
	}

	return append(rows, m.you.Render("╰"+strings.Repeat("─", wide+2)+"╯")), append(files, -1)
}

// floatPanel puts the panel over the right side of the diff's rows.
func (m model) floatPanel(rows []string) []string {
	panel, _ := m.drawPanel(m.w, len(rows))
	for i, l := range panel[:min(len(panel), len(rows))] {
		rows[i] = fit(ansi.Truncate(rows[i], m.panelAt()-1, "")+ansi.ResetStyle, m.panelAt()) + l
	}

	return rows
}

// overPanel is whether a place on the screen is in the panel, and which file is there, or -1.
func (m model) overPanel(x, y int) (file int, over bool) {
	if !m.showsPanel() {
		return -1, false
	}

	_, files := m.drawPanel(m.w, m.bodyRows())
	if y -= headRows; x < m.panelAt() || y < 0 || y >= len(files) {
		return -1, false
	}

	return files[y], true
}

// panelAt is the column where the panel begins.
func (m model) panelAt() int { return m.w - min(panelWide, m.w-6) - 5 }

// panelLines are all lines of the panel, in w columns: each file under its folder.
func (m model) panelLines(w int) []panelLine {
	var all []panelLine

	folder, waits := ".", false

	for i, f := range m.shown.diff.files {
		if of := path.Dir(f.Name); of != folder || f.Waits != waits {
			if folder, waits = of, f.Waits; of != "." {
				end := ansi.TruncateLeft(of+"/", max(0, ansi.StringWidth(of)+2-w), "…")
				all = append(all, panelLine{m.dim.Render(end), -1})
			}
		}

		counts := m.lineCounts(f.Added, f.Deleted)

		switch {
		case f.Binary:
			counts = m.dim.Render("binary")
		case f.Added+f.Deleted > 0:
		case f.Was != "":
			counts = m.dim.Render("renamed")
		case f.OldMode != "" && f.NewMode != "":
			counts = m.dim.Render("mode")
		default:
			counts = m.dim.Render("empty")
		}

		name := path.Base(f.Name)
		if folder != "." {
			name = "  " + name
		}

		mark := ""
		if f.Waits {
			mark = m.you.Render("◆ ")
		}

		room := w - ansi.StringWidth(mark+counts) - 1
		all = append(all, panelLine{mark + fit(cutMiddle(name, room), room) + " " + counts, i})
	}

	return all
}

// pickFile picks a file in the panel, and has the diff go there.
func (m model) pickFile(file int) model {
	files := m.shown.diff.files
	m.panel.pick = min(max(0, file), len(files)-1)
	m.from = files[m.panel.pick].at

	return m
}

// pressPanel takes a key for the panel. ok is false for any other key.
func (m model) pressPanel(msg tea.KeyPressMsg) (next model, ok bool) {
	switch msg.String() {
	case "down", "j":
		return m.pickFile(m.panel.pick + 1), true
	case "up", "k":
		return m.pickFile(m.panel.pick - 1), true
	case "enter", "e":
		m.panel.open = false
	case "q", "esc":
		m.from, m.panel.open = m.panel.was, false
	default:
		return m, false
	}

	return m, true
}

// showsPanel is whether the panel is on the screen.
func (m model) showsPanel() bool { return m.panel.open && m.showsDiff() && !m.help }
