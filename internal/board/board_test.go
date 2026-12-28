package board

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
)

func TestHelpOpensAndCloses(t *testing.T) {
	m := newModel(t.Context(), nil)
	m.w, m.h = 100, 40
	press := func(key tea.Key) {
		next, _ := m.Update(tea.KeyPressMsg(key))
		m = next.(model)
	}

	press(tea.Key{Code: '?', Text: "?"})

	if !strings.Contains(m.draw(), "Each job is a Claude Code session") {
		t.Fatalf("? shows no help:\n%s", ansi.Strip(m.draw()))
	}

	press(tea.Key{Code: 'j', Text: "j"})

	if m.help {
		t.Error("the next key leaves the help open")
	}
}

// TestHelpReadsToItsEnd checks that a person can read all of the help on a small terminal, from its top each time. Once
// they close it, the text behind it is where they left it.
func TestHelpReadsToItsEnd(t *testing.T) {
	m := newModel(t.Context(), nil)
	m.w, m.h = 80, 24
	press := func(key tea.Key) string {
		next, _ := m.Update(tea.KeyPressMsg(key))
		m = next.(model)

		return ansi.Strip(m.draw())
	}

	space, help := tea.Key{Code: tea.KeySpace, Text: " "}, tea.Key{Code: '?', Text: "?"}
	next, _ := m.showLook(looked{now: kiln.Now{Specs: []string{"long"}}})
	m = next.(model)
	m.shown = detailed{of: m.rows[0], text: strings.Repeat("- a line\n", 60)}
	behind := press(space)

	for range 2 {
		text := press(help)
		if !strings.Contains(text, "Each job is a Claude Code session") {
			t.Fatalf("the help does not open at its top:\n%s", text)
		}

		read := text
		for range 20 {
			text = press(space)
			read += "\n" + text
		}

		for _, want := range []string{"drop a job", "Sessions go on without the board", "work, ▪ failed."} {
			if !strings.Contains(read, want) {
				t.Errorf("space never shows %q in the help, and ends at:\n%s", want, text)
			}
		}

		for l := range strings.SplitSeq(read, "\n") {
			if ansi.StringWidth(l) > m.w {
				t.Errorf("a line runs past the right edge: %q", l)
			}
		}

		if back := press(tea.Key{Code: 'b', Text: "b"}); back == text {
			t.Errorf("b does not scroll the help back:\n%s", back)
		}

		if text := press(tea.Key{Code: tea.KeyEscape}); text != behind {
			t.Errorf("behind the help, the text moved:\n%s\nwant:\n%s", text, behind)
		}
	}
}

// TestLongNamesDiffer checks that a person can tell two jobs apart whose long names differ only at their end.
func TestLongNamesDiffer(t *testing.T) {
	m := newModel(t.Context(), nil)
	m.w, m.h = 100, 40

	var jobs []kiln.JobNow

	for _, end := range []string{"ansi", "term"} {
		id := "deps-go-github-com-charmbracelet-x-" + end
		jobs = append(jobs, kiln.JobNow{ID: id, State: job.Ready})
	}

	next, _ := m.showLook(looked{now: kiln.Now{Jobs: jobs}})

	text := ansi.Strip(next.(model).draw())
	for _, want := range []string{"deps-go-githu…racelet-x-ansi ", "deps-go-githu…racelet-x-term "} {
		if !strings.Contains(text, want) {
			t.Errorf("the board does not show %q:\n%s", want, text)
		}
	}
}

// TestLongTextScrolls checks that a person can reach the end of a report that is longer than its part of the screen.
func TestLongTextScrolls(t *testing.T) {
	m := newModel(t.Context(), nil)
	m.w, m.h = 80, 24
	next, _ := m.showLook(looked{now: kiln.Now{Specs: []string{"long"}}})

	m = next.(model)
	m.shown = detailed{of: m.rows[0], text: strings.Repeat("- a line\n", 60) + "- the end\n"}
	if text := ansi.Strip(m.draw()); !strings.Contains(text, "more: space") {
		t.Fatalf("nothing says that there is more:\n%s", text)
	}

	for range 20 {
		next, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeySpace, Text: " "}))
		m = next.(model)
	}

	if text := ansi.Strip(m.draw()); !strings.Contains(text, "the end") {
		t.Errorf("space never reaches the end:\n%s", text)
	}
}

// TestQuestionFits checks that a person reads what y would delete, and that the board waits for it, however long the
// job's name is.
func TestQuestionFits(t *testing.T) {
	m := newModel(t.Context(), nil)
	m.w, m.h = 80, 24
	one := job.Facts{ID: "deps-go-github-com-charmbracelet-x-ansi", State: job.Ready}
	next, _ := m.showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{{Facts: one}}}})
	m = next.(model)
	m.shown = detailed{of: m.rows[0]}

	next, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: 'x', Text: "x"}))
	foot := ansi.Strip(next.(model).foot())
	if !strings.HasSuffix(foot, "x-ansi, and delete its work? y/n") || ansi.StringWidth(foot) > m.w {
		t.Errorf("the last line reads %q", foot)
	}
}

// TestQuestionStaysUntilAnswered checks that the board shows what y would delete for as long as y deletes it.
func TestQuestionStaysUntilAnswered(t *testing.T) {
	m := newModel(t.Context(), nil)
	m.w, m.h = 100, 40
	next, _ := m.showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{{ID: "one", State: job.Ready},
		{ID: "two", State: job.Ready}}}})
	m = next.(model)
	m.shown = detailed{of: m.rows[0]}

	const question = "Close the tab of one, and delete its work? y/n"

	for _, msg := range []tea.Msg{
		tea.KeyPressMsg(tea.Key{Code: 'x', Text: "x"}),
		tea.MouseClickMsg{X: 5, Y: headRows + 2},
		tea.MouseWheelMsg{X: 5, Y: headRows + 2, Button: tea.MouseWheelUp},
		did{what: "told two"},
	} {
		next, _ = m.Update(msg)
		m = next.(model)
		if foot := ansi.Strip(m.foot()); !strings.Contains(foot, question) {
			t.Errorf("after %T, the last line reads %q, want %q", msg, foot, question)
		}
	}

	next, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: 'n', Text: "n"}))
	if foot := ansi.Strip(next.(model).foot()); strings.Contains(foot, question) {
		t.Errorf("n leaves the question: %q", foot)
	}
}

// TestSelectionStays checks that the row that followed is selected once the selected one leaves the board, so that the
// person does not lose their place.
func TestSelectionStays(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	one := func(id string, s job.State) kiln.JobNow {
		return kiln.JobNow{ID: id, State: s, Spec: true}
	}

	event := func(what string, after time.Duration) book.Event {
		return book.Event{What: what, Job: "old", At: start.Add(after)}
	}

	m := newModel(t.Context(), nil)
	look := func(now kiln.Now) {
		next, _ := m.showLook(looked{now: now})
		m = next.(model)
	}

	past := []book.Event{event(string(job.Landed), 0)}
	look(kiln.Now{Jobs: []kiln.JobNow{one("first", job.Stuck), one("second", job.Working)}, Log: past})

	if r, _ := m.selected(); r.name() != "first" {
		t.Fatalf("the board starts at %q, want the first row", m.key)
	}

	m.shown = detailed{of: m.rows[0], text: strings.Repeat("- a line\n", 60)}
	m.w, m.h = 80, 24
	if m = m.scroll(10); m.from == 0 {
		t.Fatal("the first job's text does not scroll")
	}

	past = append(past, event(string(job.Landed), time.Minute))
	look(kiln.Now{Jobs: []kiln.JobNow{one("second", job.Working)}, Log: past})

	if r, _ := m.selected(); r.name() != "second" {
		t.Errorf("after the first job left, the board selects %q, want the second", m.key)
	}

	if m.from != 0 {
		t.Errorf("the second job's text opens at line %d, want its top", m.from)
	}
}
