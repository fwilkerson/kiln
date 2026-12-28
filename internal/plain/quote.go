package plain

import (
	"regexp"
	"strings"
)

// CodeSpan quotes a line of text as code within a sentence in Markdown.
func CodeSpan(text string) string {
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

// ErrorNote is a note that says what went wrong and quotes the error. Its first line holds the error's first line,
// since a list shows no more of it.
func ErrorNote(what string, err error) string {
	text := strings.TrimSpace(err.Error())

	first, _, more := strings.Cut(text, "\n")
	note := what + ": " + CodeSpan(first)
	if more {
		note += "\n\n" + Fence("text", text)
	}

	return note
}

// Fence quotes text as a block of code in Markdown, whatever the text holds. The note of a job is Markdown, so what a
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

// ticks matches each run of backticks in a text. The mark around quoted text has to be longer than any of them, or the
// quote would end early.
var ticks = regexp.MustCompile("`+")
