package board

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// TestDetailsKeepWhatWasPrinted checks that what a program printed is shown line by line, with each character.
func TestDetailsKeepWhatWasPrinted(t *testing.T) {
	long := strings.Repeat("word ", 40) + "and the end"
	for _, c := range []struct {
		name string
		now  kiln.Now
		want []string
	}{
		{
			"a check that broke",
			kiln.Now{Monitors: []kiln.MonitorNow{{Name: "bugs", Check: "ls", Prompt: "Fix it.",
				Last: book.Watch{What: book.Broken, Note: "the check failed: exit status 1\n*a* and __b__\n```\nx\ty\n" + long,
					Dropped: []string{"bugs/__c__.md"}}}}},
			[]string{"the check failed: exit status 1", "*a* and __b__", "```", "x   y", "and the end", "bugs/__c__.md",
				"What a session is told"},
		},
		{
			"a commit with a block of code",
			kiln.Now{Log: []book.Event{{What: string(job.Landed), Job: "a", Reports: []string{"It works."}, Commits: []string{"abc"}}}},
			[]string{"abc fix: it", "```", "__init__.py | 2 +-"},
		},
		{
			"an error",
			kiln.Now{Specs: []string{"gone"}},
			[]string{"git show: exit status 128:", "no <spec> at __main__"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newModel(t.Context(), shelf{commit: "abc fix: it\n\n```\ncode\n```\n\n__init__.py | 2 +-"})
			m.w, m.h = 100, 60
			next, _ := m.showLook(looked{now: c.now})
			m = next.(model)
			m.reading = false // the read that took began is not run here
			_, read := m.readSelected()
			next, _ = m.Update(read())
			m = next.(model)

			var shown []string

			for _, l := range m.lines(80) {
				if ansi.StringWidth(l) > 79 {
					t.Errorf("%q is wider than its part of the screen", ansi.Strip(l))
				}

				shown = append(shown, strings.TrimSpace(ansi.Strip(l)))
			}

			for _, want := range c.want {
				found := false
				for _, l := range shown {
					found = found || l == want || want == "and the end" && strings.HasSuffix(l, want)
				}

				if !found {
					t.Errorf("no line reads %q:\n%s", want, strings.Join(shown, "\n"))
				}
			}
		})
	}
}

// TestLatelyListsAJobOnce checks that LATELY tells of a job's last landing, and of a drop only where nothing landed. A
// later job with the same name has a line of its own.
func TestLatelyListsAJobOnce(t *testing.T) {
	var log []book.Event

	for i, e := range []book.Event{{What: job.Started}, {What: string(job.Landed), Note: "first"},
		{What: string(job.Landed), Note: "second"}, {What: string(job.Dropped), Note: "third"}, {What: job.Started},
		{What: string(job.Dropped), Note: "fourth"}} {
		e.Job, e.At = "a", time.Unix(int64(i), 0)
		log = append(log, e)
	}

	var got []string
	for _, e := range book.Ends(log) {
		got = append(got, e.Note)
	}

	if want := []string{"fourth", "second"}; !slices.Equal(got, want) {
		t.Errorf("LATELY lists %q, want %q", got, want)
	}
}

// TestQuestionIsShownAsAsked checks that the list changes nothing in what a session asks, which is not Markdown.
func TestQuestionIsShownAsAsked(t *testing.T) {
	const ask = "Run `rm` src/**/a/**/*.tmp?"

	m := newModel(t.Context(), nil)
	j := kiln.JobNow{ID: "a", State: job.Working, Open: true,
		Live: rex.Status{State: rex.Blocked, Says: claudetest.AskingStatus(ask + "\nor\tnot")}}
	if got := ansi.Strip(m.row(row{job: &j}, 100)); !strings.Contains(got, ask+" or not") {
		t.Errorf("the row reads %q, want %q in it", got, ask)
	}
}

// TestReturnGoesToATab checks that return on any row goes to the tab that the row is about, or says that there is none.
func TestReturnGoesToATab(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	jobNow := func(id, from string, s job.State) kiln.JobNow {
		return kiln.JobNow{ID: id, From: from, State: s, Started: at, Block: id, Open: true}
	}

	build := jobNow("bugs", "bugs", job.Landed) // a spec may have a monitor's name
	build.Spec = true
	again := jobNow("bugs-a", "bugs", job.Working)
	again.Started = at.Add(time.Hour)
	bugs := kiln.MonitorNow{Name: "bugs"}
	landed := func(id string) book.Event {
		return book.Event{What: string(job.Landed), Job: id, At: at.Add(time.Minute)}
	}

	for _, c := range []struct {
		name, key string
		now       kiln.Now
		want      string // the job whose tab is shown
		says      []string
	}{
		{"a monitor with two sessions", "monitor bugs", kiln.Now{Monitors: []kiln.MonitorNow{bugs}, Jobs: []kiln.JobNow{
			build, jobNow("deps", "deps", job.Working), jobNow("bugs-done", "bugs", job.Done),
			jobNow("bugs-a", "bugs", job.Working), jobNow("bugs-b", "bugs", job.Working)}}, "bugs-a", []string{"bugs-a"}},
		{"a monitor whose older session waits", "monitor bugs", kiln.Now{Monitors: []kiln.MonitorNow{bugs},
			Jobs: []kiln.JobNow{jobNow("bugs-a", "bugs", job.Ready), jobNow("bugs-b", "bugs", job.Working)}}, "bugs-b",
			[]string{"bugs-b"}},
		{"a monitor whose only session waits", "monitor bugs", kiln.Now{Monitors: []kiln.MonitorNow{bugs},
			Jobs: []kiln.JobNow{jobNow("bugs-a", "bugs", job.Ready)}}, "bugs-a", []string{"bugs-a"}},
		{"a monitor with nothing at work", "monitor bugs", kiln.Now{Monitors: []kiln.MonitorNow{bugs},
			Jobs: []kiln.JobNow{build, jobNow("bugs-done", "bugs", job.Done)}}, "", []string{"bugs has no session", "r "}},
		{"a spec that has just landed", endKey(landed("bugs")),
			kiln.Now{Jobs: []kiln.JobNow{build}, Log: []book.Event{landed("bugs")}}, "bugs", []string{"bugs"}},
		{"a job that is over", endKey(landed("bugs-a")),
			kiln.Now{Jobs: []kiln.JobNow{again}, Log: []book.Event{landed("bugs-a")}}, "",
			[]string{"the tab of bugs-a is closed", "space "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var went string

			m := newModel(t.Context(), shelf{went: &went})
			m.w, m.h = 100, 40
			next, _ := m.showLook(looked{now: c.now})
			m = next.(model)
			m.selection = selection{key: c.key}
			offers := strings.Contains(ansi.Strip(m.foot()), "⏎")
			next, do := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			m = next.(model)

			if do != nil {
				do()
			}

			if went != c.want {
				t.Errorf("return goes to the tab of %q, want %q", went, c.want)
			}

			if offers != (c.want != "") {
				t.Errorf("the foot offers return: %v, want %v", offers, c.want != "")
			}

			for _, want := range c.says {
				if foot := ansi.Strip(m.foot()); !strings.Contains(foot, want) {
					t.Errorf("the last line reads %q, want %q in it", foot, want)
				}
			}
		})
	}
}

// shelf is a repository that holds one commit and no specs.
type shelf struct {
	Repo

	commit string
	went   *string // the job whose tab was shown last
}

func (s shelf) Commits(context.Context, []string) (string, error) { return s.commit, nil }

func (s shelf) Focus(_ context.Context, session string) error {
	*s.went = session
	return nil
}

func (s shelf) Spec(context.Context, string) (string, error) {
	return "", errors.New("git show: exit status 128:\nno <spec> at __main__")
}
