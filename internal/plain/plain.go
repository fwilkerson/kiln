// Package plain makes text that a person or a check can read of what a program printed for a terminal, and quotes text
// in Markdown, so that it shows as it is.
package plain

import (
	"strings"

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
