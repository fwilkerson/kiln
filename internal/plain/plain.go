// Package plain makes text that is safe and clear to show. By what one has:
//
//	what a program printed    Text leaves out its colors, Tail keeps only its end, and Colored keeps the colors
//	what a file holds         Visible shows a sign for each character that a terminal would act on or not show
//	text for a note           CodeSpan, Fence and ErrorNote quote it in Markdown, so that it shows as it is
package plain

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Colored is what a program printed with its colors, and without all else that a terminal would act on.
func Colored(printed string) string {
	var (
		kept  strings.Builder
		state byte
	)

	for printed = strings.ReplaceAll(printed, "\t", " "); printed != ""; {
		part, width, size, next := ansi.DecodeSequence(printed, state, nil)
		if width > 0 || part == "\n" || color.MatchString(part) {
			kept.WriteString(part)
		}

		printed, state = printed[size:], next
	}

	return kept.String()
}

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

// Visible shows a sign for each character but those that a terminal draws. A file could otherwise hide from the
// developer what it holds. The selector that many an emoji ends in gets a sign as well, since a row of them can spell a
// text.
func Visible(text string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\n' || c == '\t':
			return c
		case c < ' ':
			return '␀' + c
		case c >= 0x7f && c < 0xa0:
			return '␡'
		case !unicode.IsPrint(c), strings.ContainsRune(blank, c),
			unicode.In(c, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			return '◌'
		}

		return c
	}, text)
}

// color matches a sequence that sets how the text after it looks.
var color = regexp.MustCompile("^\x1b\\[[0-9;:]*m$")

// blank holds the characters that Unicode counts as symbols, letters or marks, though their shape is empty by design:
// one of braille, the sign for an object that text cannot hold, two of Egyptian hieroglyphs, one of the Khitan small
// script, and one of musical notes.
const blank = "\u2800\ufffc\U00013441\U00013442\U00016fe4\U0001d159"
