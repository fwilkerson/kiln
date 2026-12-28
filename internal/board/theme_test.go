package board

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"charm.land/lipgloss/v2"
)

func TestLineDropsTheMarks(t *testing.T) {
	got := ansi.Strip(newTheme(true).line("\n## **Fixed** `Page(11, 3)` for good\n\nMore", lipgloss.NewStyle()))
	if want := "Fixed Page(11, 3) for good …"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

// TestLineKeepsTheWords checks that the list drops marks of Markdown only, and nothing that looks like them.
func TestLineKeepsTheWords(t *testing.T) {
	for text, want := range map[string]string{
		"May I run rm **/*.tmp?":            "May I run rm **/*.tmp?",
		"Fixed __init__.py and a/*b*.md":    "Fixed __init__.py and a/*b*.md",
		"#12 is fixed":                      "#12 is fixed",
		"Run kiln build <spec>":             "Run kiln build <spec>",
		"- one of [two](https://a.b)":       "- one of [two](https://a.b)",
		"Fixed `a**b**c` and **`d` too**":   "Fixed a**b**c and d too",
		"kiln failed: `` git `x` failed ``": "kiln failed: git `x` failed",
	} {
		if got := ansi.Strip(newTheme(true).line(text, lipgloss.NewStyle())); got != want {
			t.Errorf("line(%q) = %q, want %q", text, got, want)
		}
	}
}

// TestListKeepsParagraphsApart checks that no paragraph of a list's item runs into the one before.
func TestListKeepsParagraphsApart(t *testing.T) {
	got := ansi.Strip(newTheme(true).markdown("- one\n\n  two\n\n  `three`\n\n  four", 40))
	if want := []string{"•", "one", "two", "three", "four"}; !slices.Equal(strings.Fields(got), want) {
		t.Errorf("the item is drawn as\n%s\nwant its paragraphs apart", got)
	}
}

// TestManyMarksDrawFewLines checks that marks of quotes and lists beyond number neither multiply the lines, which froze
// the board, nor cost a word.
func TestManyMarksDrawFewLines(t *testing.T) {
	for _, mark := range []string{">", "> ", "- ", "* + ", "1. ", "- > "} {
		lines := newTheme(true).page(strings.Repeat(mark, 60)+"a few words\n\n- after", false, 60)
		if len(lines) > 60 {
			t.Errorf("60 times %q takes %d lines, want at most 60", mark, len(lines))
		}

		drawn := strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, " "))), " ")
		for _, words := range []string{"few", "words", "• after"} {
			if !strings.Contains(drawn, words) {
				t.Errorf("60 times %q lost %q", mark, words)
			}
		}
	}
}

func TestMarkdownFitsItsWidth(t *testing.T) {
	text := "# Title\n\nA sentence with `code` and **bold words** that goes on past the edge.\n\n- one\n- two\n"

	drawn := newTheme(true).markdown(text, 30)
	for l := range strings.SplitSeq(drawn, "\n") {
		if w := ansi.StringWidth(l); w > 30 {
			t.Errorf("%q takes %d columns, want at most 30", ansi.Strip(l), w)
		}
	}

	plain := ansi.Strip(drawn)
	for _, mark := range []string{"# ", "`", "**"} {
		if strings.Contains(plain, mark) {
			t.Errorf("the drawn text still holds the mark %q:\n%s", mark, plain)
		}
	}
}

// TestMarkdownKeepsTheWords checks that nothing a person wrote is taken for HTML or for an address, and dropped.
func TestMarkdownKeepsTheWords(t *testing.T) {
	for _, text := range []string{
		"Run kiln build <spec>",
		"<details>",
		"<!-- not yet -->",
		"- a <b> in a list",
		"[note]: this-is-shown",
	} {
		got, want := ansi.Strip(newTheme(true).markdown(text, 60)), strings.TrimPrefix(text, "- ")
		if !strings.Contains(got, want) {
			t.Errorf("%q is drawn as %q", text, got)
		}
	}

	table := "| key | what |\n|---|---|\n| a | the <name> |\n"
	if got := ansi.Strip(newTheme(true).markdown(table, 60)); !strings.Contains(got, "the <name>") {
		t.Errorf("the table lost a word:\n%s", got)
	}
}

// TestPickCoversTheRow checks that the selected row's background goes on after a word with a color of its own.
func TestPickCoversTheRow(t *testing.T) {
	m := newTheme(true)
	start, _, _ := strings.Cut(m.picked.Render(" "), " ")
	if got := m.highlight(m.good.Render("a") + " b"); !strings.Contains(got, start+" b") {
		t.Errorf("pick = %q, want the background %q before the last word too", got, start)
	}
}

// TestQuotesFillTheirWidth checks that no line of a quote within a quote runs past the edge and breaks again.
func TestQuotesFillTheirWidth(t *testing.T) {
	for _, l := range newTheme(true).page("> > "+strings.Repeat("some words here ", 12), false, 40)[2:] {
		if got := ansi.Strip(l); !strings.HasPrefix(got, "│ │ ") {
			t.Errorf("%q has lost its bars", got)
		}
	}
}

// TestTabsKeepTheList checks that a list indented with tabs is drawn as one with spaces.
func TestTabsKeepTheList(t *testing.T) {
	m := newTheme(true)
	for tabs, spaces := range map[string]string{
		"-\tone\n\t- two":          "-   one\n    - two",
		"1.\tone\n\n\tmore *text*": "1.  one\n\n    more *text*",
	} {
		if got, want := m.markdown(tabs, 40), m.markdown(spaces, 40); got != want {
			t.Errorf("%q is drawn as\n%s\nwant\n%s", tabs, ansi.Strip(got), ansi.Strip(want))
		}
	}
}
