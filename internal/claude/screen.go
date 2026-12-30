package claude

import (
	"regexp"
	"strings"

	"github.com/fwilkerson/kiln/internal/plain"
)

// Rule matches a rule, which Claude Code draws across the whole tab. It gets shorter where there is less room.
var Rule = regexp.MustCompile(`[─▔]{10,}`)

// Mark is what Claude Code puts before the choice of a question that a return would take, and before its input.
const Mark = "❯"

// Part is the part of a question that a session's screen shows, with its answers and without the keys. It is "" for a
// screen that shows none. For the last step, it says who can take that in place of the choices, since no words do.
func Part(screen string) string {
	if asked := question(screen); Submits(asked) {
		return strings.TrimSpace(asked[:firstChoice.FindStringIndex(asked)[0]]) + "\n\n" + sendsOff
	}

	return strings.TrimSpace(keysLine.ReplaceAllString(question(screen), ""))
}

// SameQuestion is whether two screens of a session ask the same, or both ask nothing. A question has other line breaks
// and rules once its tab gets another width.
func SameQuestion(a, b string) bool { return unwrapped(question(a)) == unwrapped(question(b)) }

// Submits is whether a session's screen, without colors, ends with the last step of a question. That step only submits
// the answers or cancels, so it drops words. The session's status names the question's first part throughout, so only
// the screen tells.
func Submits(screen string) bool {
	at := strings.LastIndex(screen, "1. "+submits)
	return at >= 0 && submitStep.MatchString(screen[at:])
}

// Topic is what tells one [Part] of a question from the next. It leaves out the answers, since those change while the
// developer chooses.
func Topic(part string) string {
	if at := firstChoice.FindStringIndex(part); at != nil {
		part = part[:at[0]]
	}

	return squeezed(ticked.ReplaceAllString(part, ""))
}

// ruler matches the line across the whole tab that Claude Code draws above a question, and below it around the input.
// Rules within a question are indented. inputTop matches the one above the input, which may also hold how many lines
// are scrolled out of it, and the name of the session. That one stays on the screen below a question too.
var (
	ruler    = regexp.MustCompile(`(?m)^[─▔]{10,}$`)
	inputTop = regexp.MustCompile(`^(?:─{10,}|─{3,} .* ─+)$`)
)

// suggested matches what Claude Code itself suggests in an input that is empty, which it draws dim. scrolled matches
// the line above an input that shows only the end of its text, and folded what stands there for a long paste.
var (
	suggested = regexp.MustCompile(`\x1b\[2m[^\n]*?\x1b\[0m`)
	scrolled  = regexp.MustCompile(`^─{3,} ↑ \d+ more `)
	folded    = regexp.MustCompile(`\[Pasted text #\d+`)
)

// sendsOff is what a session waits for on the last step of a question. [Say] stops there only for a person's sake.
const sendsOff = "Only the developer can send these answers off, with 1 on the board or in its tab."

// submits is the choice of a question's last step that sends off the answers.
const submits = "Submit answers"

// mark matches a line with a [Mark]. choice matches what stands between that and the text of a numbered answer.
var (
	mark   = regexp.MustCompile(`(?m)^[ \t]*` + Mark)
	choice = regexp.MustCompile(`^ \d+\. (?:\[.\] )?`)
)

// goesOn matches the line that goes on from a part that takes several answers, where a return would take it. A
// question with no other part has Submit there. skipped matches what the last step says of a part without an answer.
var (
	goesOn  = regexp.MustCompile(`(?m)^ *` + Mark + ` +(?:Next|Submit)$`)
	skipped = regexp.MustCompile(`(?m): +Not answered$`)
)

// keysLine matches the last line of a question, on the keys that Claude Code takes there, and the name of the session
// below it.
var keysLine = regexp.MustCompile(`\n[^\n]*\besc to cancel\s*(?:─+ .* ─+\s*)?$`)

// ticked matches what changes on the screen of a question while a person chooses.
var ticked = regexp.MustCompile(`[✔☐☒❯←→]`)

// firstChoice matches the first of a question's numbered answers.
var firstChoice = regexp.MustCompile(`(?m)^[ ` + Mark + `]*1\. `)

// submitStep matches the last step of a question in Claude Code, where the screen ends with it. One paragraph on the
// keys follows it, and the line with the name of a session that has one.
var submitStep = regexp.MustCompile(
	`^1\. ` + submits + `[ \t\r]*\n[ \t` + Mark + `]*2\. Cancel[ \t\r]*\n[ \t\r]*\n(?:[ \t\r]*[^\s][^\n]*\n?)*` +
		`\s*(?:─{10,} .* ─+\s*)?$`)

// field is where a session takes words: its input, or the marked choice of a question.
type field struct {
	text  string
	input bool
	cut   bool // whether text does not show all that the input holds
}

// took is whether the field, which was another before a paste, holds the words now. The input may show only a part of
// them, or a note in their place. A paste marks the choice that takes words, and that shows them whole.
func (f field) took(words string, was field) bool {
	if f.text == was.text || f.input {
		return f.text != was.text
	}

	first, _, _ := strings.Cut(strings.TrimSpace(bare(words)), "\n\n")

	return strings.Contains(squeezed(f.text), squeezed(first))
}

// bare is a screen without colors, and without the spaces that end its lines.
func bare(screen string) string {
	lines := strings.Split(plain.Text(screen), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}

	return strings.Join(lines, "\n")
}

// fieldOf finds where a return would go on a session's screen. ok is false where that is no place for words, such as a
// menu.
func fieldOf(screen string) (f field, ok bool) {
	lines := strings.Split(bare(screen), "\n")
	end := len(lines) - 1
	for end >= 0 && !ruler.MatchString(lines[end]) {
		end--
	}

	top := end - 1
	for top >= 0 && !inputTop.MatchString(lines[top]) {
		top--
	}

	below := strings.Join(lines[end+1:], "\n")
	marks := mark.FindAllStringIndex(below, -1)
	// Below the input stands the developer's status line, which may start with the same sign.
	if top >= 0 && !firstChoice.MatchString(below) {
		text, open := strings.CutPrefix(strings.Join(lines[top+1:end], "\n"), Mark)
		tail := scrolled.MatchString(lines[top])
		if open || tail {
			return field{text: strings.TrimSpace(text), input: true, cut: tail || folded.MatchString(text)}, true
		}
	}

	if len(marks) == 0 || Submits(below) {
		return field{}, false
	}

	marked := below[marks[len(marks)-1][1]:]
	if at := choice.FindStringIndex(marked); at != nil {
		marked, _, _ = strings.Cut(marked[at[1]:], "\n\n")
		return field{text: marked}, true
	}

	return field{}, true // a line of a question without a number, such as the one that goes on
}

// needsNoWords is whether a return would go on from a step of a question that has its answer, or send all answers off.
// Where a part was skipped, sending them off is for a person to decide.
func needsNoWords(screen string) bool {
	asked := question(screen)
	sends := Submits(asked) && strings.Contains(asked, Mark+" 1. "+submits) // the mark may be on Cancel

	return goesOn.MatchString(asked) || sends && !skipped.MatchString(asked)
}

// question is the part of a session's screen that asks, without colors, or "" where it shows no numbered answers. What
// stands above it, such as how long a command has run, changes while the question stays.
func question(screen string) string {
	text := strings.TrimSpace(bare(screen))
	if rules := ruler.FindAllStringIndex(text, -1); len(rules) > 0 {
		text = text[rules[len(rules)-1][1]:]
	}

	if !firstChoice.MatchString(text) {
		return ""
	}

	return text
}

// squeezed is text without its spaces and line breaks, since Claude Code wraps what it shows.
func squeezed(text string) string { return strings.Join(strings.Fields(text), "") }

// unsaid is what is left of words after those that the input holds, where an earlier try pasted them and pressed no
// return. Where the input holds anything else, that is all of them.
func unsaid(words, held string) string {
	held = squeezed(held)
	for i := range words {
		if squeezed(words[:i]) == held {
			return words[i:]
		}
	}

	if squeezed(words) == held {
		return ""
	}

	return words
}

// unwrapped is text without all that follows from the width of the tab.
func unwrapped(text string) string { return squeezed(Rule.ReplaceAllString(text, "")) }
