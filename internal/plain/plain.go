// Package plain makes text that is safe and clear to show. By what one has:
//
//	what a program printed    Text leaves out its colors, and Tail keeps only its end
//	what a file holds         Visible shows a sign for each character that a terminal would act on or not show
//	text for a note           Span, Fence and Quoted quote it in Markdown, so that it shows as it is
package plain

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Tail returns the last lines of what a program printed, without colors, and at most 8,000 bytes of them.
func Tail(text string, lines int) string {
	text = strings.TrimSpace(Text(text))
	all := strings.Split(text, "\n")
	text = strings.Join(all[max(0, len(all)-lines):], "\n")

	return strings.ToValidUTF8(text[max(0, len(text)-8000):], "")
}

// Text is what a program printed, without colors and other escape sequences. A sequence that has no end would hide
// what follows it, so its line keeps all but the escape characters.
func Text(printed string) string {
	lines := strings.Split(printed, "\n")
	for i, l := range lines {
		const end = "|"

		bare, whole := strings.CutSuffix(ansi.Strip(l+end), end)
		if !whole {
			bare = strings.ReplaceAll(l, "\x1b", " ")
		}

		lines[i] = bare
	}

	return strings.Join(lines, "\n")
}

// Visible shows each character that a terminal would act on, or not show, as a sign. A file could otherwise hide from
// the developer what it holds.
func Visible(text string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\n' || c == '\t':
			return c
		case c < ' ':
			return '␀' + c
		case c >= 0x7f && c < 0xa0:
			return '␡'
		case unicode.Is(unicode.Cf, c): // such as one that turns the direction of the text
			return '◌'
		}

		return c
	}, text)
}
