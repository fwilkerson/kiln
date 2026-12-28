// Package report finds the parts in what a session reports of its work. kiln asks for them in the session's first
// message, a line for each:
//
//	left (code-review): one folder is still not looked at. Why: that would block every landing
//
// The word is a [Kind], and the parentheses name the review that found the matter, and how many finds the line is for.
// Nobody checks what a session writes, so [Read] takes the lines wherever they stand, with whatever marks of Markdown,
// and a report with none of them is one too.
package report

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Kind is what a line of a report is about.
type Kind string

// The kinds, in the order in which they matter to a reader.
const (
	Left    Kind = "left"    // left open, or not shown to work
	Changed Kind = "changed" // built other than the session was told
	Filed   Kind = "filed"   // filed as a bug, whose report it names
	Fixed   Kind = "fixed"   // fixed, of what a review found
	Clean   Kind = "clean"   // a review that found nothing
	Tried   Kind = "tried"   // how the session saw its work do what it should
)

// Item is a line of a report.
type Item struct {
	Kind Kind
	// Text is Markdown on one line, as is Why, which is the reason or "".
	Text, Why string
	// By names the review that found it, or is "". Count is how many finds of it this stands for.
	By    string
	Count int
}

// Report is what a session said of its work.
type Report struct {
	// Lead is the first sentence, which says what the work does.
	Lead string
	// Items are the lines that have a [Kind], the first kind first.
	Items []Item
	// Rest is what else is said beside the lead, a paragraph or a line of a list in each. It is only for a report
	// without Items.
	Rest []string
}

// IsFind is whether the item says what became of something that a review found. ran are the skills of the reviews that
// kiln saw. A session may have run others, but what stands in parentheses may also be no review.
func (i Item) IsFind(ran []string) bool {
	skill, more, _ := strings.Cut(i.By, " ")

	return i.Kind != Clean && i.Kind != Tried && skill != "" && (more == "" || slices.Contains(ran, skill))
}

// Tells is whether the item says what a review by a skill found, or that it found nothing.
func (i Item) Tells(skill string) bool {
	by, _, _ := strings.Cut(i.By, " ")
	return by == skill && i.Kind != Tried
}

// Read reads all that a session reported of its work, the oldest first. kiln may have sent the work back in between, or
// the session said on its way that it waits for something. So the lead is that of the first report which tells what
// became of the work, or else of the longest.
func Read(said ...string) Report {
	var (
		all  Report
		main = -1 // where the report with the lead is
	)

	for i, text := range said {
		r := parse(text)
		tells := func(i Item) bool { return i.Kind != Tried }

		if first := !slices.ContainsFunc(all.Items, tells); first &&
			(main < 0 || slices.ContainsFunc(r.Items, tells) || len(text) > len(said[main])) {
			main, all.Lead = i, r.Lead
		}

		for _, item := range r.Items {
			if !slices.Contains(all.Items, item) {
				all.Items = append(all.Items, item)
			}
		}
	}

	if len(all.Items) == 0 {
		for i, text := range said {
			r := parse(text)
			if i != main && r.Lead != "" {
				all.Rest = append(all.Rest, r.Lead)
			}

			all.Rest = append(all.Rest, r.Rest...)
		}
	}

	slices.SortStableFunc(all.Items, func(a, b Item) int {
		return slices.Index(kinds, a.Kind) - slices.Index(kinds, b.Kind)
	})

	return all
}

var kinds = []Kind{Left, Changed, Filed, Fixed, Clean, Tried}

var (
	// line matches the first line of an item, with or without a mark of a list, and with its word in bold or not.
	line = regexp.MustCompile("(?i)^\\s*(?:[-*+]\\s+|[0-9]+[.)]\\s+)?" +
		"[*_`]*(left|changed|filed|fixed|clean|tried)[*_`]*\\s*(?:\\(([^()]*)\\))?[*_`]*\\s*:[*_`]*\\s*(\\S.*)$")
	reason   = regexp.MustCompile(`(?:^|\s)[*_]*Why:[*_]*\s*`)
	bullet   = regexp.MustCompile(`^\s*(?:[-*+]|[0-9]+[.)])\s+`)
	fence    = regexp.MustCompile("^\\s*(?:```|~~~)")
	sentence = regexp.MustCompile(`^.*?[.!?](?: |$)`)
)

// longest is how many letters a lead has at most. What a longer one says beyond that goes to [Report.Rest].
const longest = 400

// newItem is the item that begins with a match of line.
func newItem(match []string) Item {
	item := Item{Kind: Kind(strings.ToLower(match[1])), Text: match[3], Count: 1}

	by, count, _ := strings.Cut(strings.Trim(match[2], " `/"), ",")
	item.By = strings.Trim(by, " `")

	if n, err := strconv.Atoi(strings.TrimSpace(count)); err == nil && n > 0 && n < 1000 {
		item.Count = n
	}

	return item
}

// oneLine is a text without its line breaks.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// parse finds the lead, the items and the rest of one report. Unlike [Read], it keeps the rest beside items.
func parse(text string) (r Report) {
	var (
		others []string // the paragraphs and lines of lists that are no item
		on     *string  // what the next line goes on with, or nil
		fenced bool
		blank  bool // whether the line before was empty
	)

	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\r\n")
		indented := strings.HasPrefix(l, "  ") || strings.HasPrefix(l, "\t")
		match := line.FindStringSubmatch(l)

		switch isFence := fence.MatchString(l); {
		case isFence:
			fenced, on = !fenced, nil
		case strings.TrimSpace(l) == "":
			blank = true
			continue
		case fenced:
			others = append(others, l)
		case match != nil:
			r.Items = append(r.Items, newItem(match))
			on = &r.Items[len(r.Items)-1].Text
		case on != nil && (indented || !blank && !bullet.MatchString(l)):
			*on += " " + bullet.ReplaceAllString(l, "")
		default:
			others = append(others, l)
			on = &others[len(others)-1]
			if strings.HasPrefix(l, "#") {
				on = nil
			}
		}

		blank = false
	}

	for i := range r.Items {
		item := &r.Items[i]
		item.Text = oneLine(item.Text)

		if at := reason.FindStringIndex(item.Text); at != nil {
			item.Text, item.Why = strings.TrimSpace(item.Text[:at[0]]), item.Text[at[1]:]
		}
	}

	for i := range others {
		others[i] = oneLine(others[i])
	}

	// A heading over the report is no sentence.
	if len(others) > 1 && strings.HasPrefix(others[0], "#") {
		others = others[1:]
	}

	if len(others) > 0 {
		lead := []rune(strings.TrimSpace(others[0]))
		if first := sentence.FindString(string(lead)); first != "" {
			lead = []rune(first)
		}

		lead = lead[:min(len(lead), longest)]
		others[0] = strings.TrimSpace(strings.TrimPrefix(others[0], string(lead)))
		r.Lead = strings.TrimSpace(string(lead))
		r.Rest = slices.DeleteFunc(others, func(s string) bool { return s == "" })
	}

	return r
}
