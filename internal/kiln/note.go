package kiln

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// ticks matches the backticks that begin and end code in Markdown.
var ticks = regexp.MustCompile("`+")

// Fence quotes text as a block of code in Markdown, whatever the text holds. A [Job]'s note is Markdown, so what a
// program printed has to stand in quotes there.
func Fence(language, text string) string {
	mark := "```"
	for _, run := range ticks.FindAllString(text, -1) {
		if len(run) >= len(mark) {
			mark = run + "`"
		}
	}

	return mark + language + "\n" + text + "\n" + mark
}

// Unstyled is what a program printed, without colors and other escape sequences. A sequence that has no end hides the
// rest of its line, and no other line.
func Unstyled(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = ansi.Strip(l)
	}

	return strings.Join(lines, "\n")
}

// quoted is a note that says what went wrong and quotes the error. Its first line holds the error's first line, since a
// list shows no more of it.
func quoted(what string, err error) string {
	text := strings.TrimSpace(err.Error())
	first, _, more := strings.Cut(text, "\n")
	note := what + ": " + span(first)
	if more {
		note += "\n\n" + Fence("text", text)
	}

	return note
}

// span quotes a line of text as code within a sentence in Markdown.
func span(text string) string {
	mark := "`"
	for _, run := range ticks.FindAllString(text, -1) {
		if len(run) >= len(mark) {
			mark = run + "`"
		}
	}

	if len(mark) > 1 {
		text = " " + text + " " // a backtick at the text's edge would run into the mark
	}

	return mark + text + mark
}
