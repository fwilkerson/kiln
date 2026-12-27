package board

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// heard is a repository that notes what the board asks of it.
type heard struct {
	Repo

	calls  *[]string
	fails  error  // what Press returns
	deaf   error  // what Say returns
	screen string // what each session shows
}

// TestAChangeStartsNoSecondRoundOfLooks checks that the look after a change has no other follow it. Each change would
// otherwise make the board look more often for as long as it is open.
func TestAChangeStartsNoSecondRoundOfLooks(t *testing.T) {
	m := newModel(t.Context(), heard{}, "")
	next, look := m.Update(did{what: "answered 1"})
	if _, again := next.Update(look()); again != nil {
		t.Error("the look after a change has another one follow")
	}
}

// TestKeysReachASession checks what each key does to a session, and that no key ends one that kiln did not start.
func TestKeysReachASession(t *testing.T) {
	question := rex.Status{State: rex.Blocked, Kind: rex.Question, Says: "answer: Which size?"}
	permission := rex.Status{State: rex.Blocked, Kind: rex.Permission, Says: "approve Bash: ls"}
	works := rex.Status{State: rex.Working}
	tab := func(live rex.Status) kiln.Now {
		return kiln.Now{Tabs: []kiln.TabNow{{Block: "block:1", Name: "Sizes", Live: live}}}
	}

	job := func(live rex.Status) kiln.Now {
		return kiln.Now{Jobs: []kiln.JobNow{{Job: kiln.Job{ID: "a", State: kiln.Working, Block: "block:2"}, Open: true,
			Live: live}}}
	}

	left, right := tea.Key{Code: tea.KeyLeft}, tea.Key{Code: tea.KeyRight}
	letter := func(r rune) tea.Key { return tea.Key{Code: r, Text: string(r)} }
	enter := tea.Key{Code: tea.KeyEnter}
	for _, c := range []struct {
		name string
		now  kiln.Now
		keys []tea.Key
		want []string
	}{
		{"a tab's question", tab(question), []tea.Key{letter('2'), left, right, letter('c')},
			[]string{"press block:1 2", "press block:1 left", "press block:1 right", "press block:1 enter"}},
		{"a job's question", job(question), []tea.Key{letter('2'), right, letter('c')},
			[]string{"press block:2 2", "press block:2 right", "press block:2 enter"}},
		{"a tab's permission", tab(permission), []tea.Key{letter('1'), right, letter('c')}, []string{"press block:1 1"}},
		{"a tab at work", tab(works), []tea.Key{letter('1'), right, letter('c')}, nil},
		{"words", tab(question), []tea.Key{letter('m'), letter('x'), letter('l'), enter}, []string{"say block:1 xl"}},
		{"return", tab(works), []tea.Key{enter}, []string{"focus block:1"}},
		{"no end", tab(question), []tea.Key{letter('a'), letter('x'), letter('y')}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var calls []string
			m := newModel(t.Context(), heard{calls: &calls}, "")
			m.w, m.h = 100, 40
			next, _ := m.took(looked{now: c.now})
			m = next.(model)
			for _, k := range c.keys {
				m.reading = false // one that began before is not run here
				_, read := m.detail()
				next, _ = m.Update(read()) // a key answers what the text shows
				next, do := next.Update(tea.KeyPressMsg(k))
				m = next.(model)
				if do != nil && m.to == nil {
					next, _ = m.Update(do())
					m = next.(model)
				}
			}

			if foot := ansi.Strip(m.foot()); c.name == "a tab's question" && !strings.Contains(foot, "c confirm") {
				t.Errorf("after an answer, the foot reads %q, want the keys for the next part", foot)
			}

			if !slices.Equal(calls, c.want) {
				t.Errorf("the keys ask for %q, want %q", calls, c.want)
			}
		})
	}
}

// TestSessionsStandWithTheJobs checks that the sessions that wait stand together, be they jobs or not, above those at
// work.
func TestSessionsStandWithTheJobs(t *testing.T) {
	m := newModel(t.Context(), nil, "")
	m.w, m.h = 100, 40
	next, _ := m.took(looked{now: kiln.Now{
		Jobs: []kiln.JobNow{{Job: kiln.Job{ID: "job-asks", State: kiln.Asks}}, {Job: kiln.Job{ID: "job-works",
			State: kiln.Working}, Open: true}},
		Tabs: []kiln.TabNow{{Block: "block:1", Name: "tab-asks", Live: rex.Status{State: rex.Blocked}},
			{Block: "block:2", Name: "tab-works", Live: rex.Status{State: rex.Working}}},
	}})
	m = next.(model)
	text := ansi.Strip(m.draw())
	at := -1
	for _, want := range []string{waiting, "job-asks", "tab-asks", working, "job-works", "tab-works"} {
		i := strings.Index(text, want)
		if i <= at {
			t.Fatalf("%q does not follow what should stand above it:\n%s", want, text)
		}

		at = i
	}

	if got := m.status().Message; !strings.HasPrefix(got, "2 waiting") {
		t.Errorf("the board tells Rex %q, want that 2 wait", got)
	}
}

// TestTheSubmitStepTakesNoWords checks that the board offers no m on a question's last step, and says what to do
// instead. A key may have led elsewhere since the board read the screen, so m works again after one.
func TestTheSubmitStepTakesNoWords(t *testing.T) {
	var calls []string
	const step = "  ❯ 1. Submit answers\n    2. Cancel\n\n  enter to select · esc to cancel\n"
	m := newModel(t.Context(), heard{calls: &calls, screen: step}, "")
	m.w, m.h = 80, 40
	next, _ := m.took(looked{now: kiln.Now{Tabs: []kiln.TabNow{{Block: "block:1",
		Live: rex.Status{State: rex.Blocked, Kind: rex.Question}}}}})
	next, _ = next.Update(detailed{key: next.(model).key, asked: rex.Status{State: rex.Blocked, Kind: rex.Question},
		text: "  \x1b[1m❯ 1. Submit answers\x1b[0m\n    2. Cancel\n\n  enter to select · esc to cancel\n\n\n" +
			"────────── bugs-gone ─\n"})
	m = next.(model)
	if foot := ansi.Strip(m.foot()); strings.Contains(foot, "m words") || !strings.Contains(foot, "1 submit") ||
		!strings.Contains(foot, "q quit") {
		t.Errorf("the foot reads %q, want how to submit and no m", foot)
	}

	for _, k := range []tea.Key{{Code: 'm', Text: "m"}, {Code: 'x', Text: "x"}, {Code: tea.KeyEnter}} {
		next, _ = next.Update(tea.KeyPressMsg(k))
	}

	if text := ansi.Strip(next.(model).draw()); !strings.Contains(text, "›\n x") ||
		!strings.Contains(text, "1 submits") || !strings.Contains(text, "←") {
		t.Fatalf("the board does not hold the words, or does not say what to do instead:\n%s", text)
	}

	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(model)
	m.reading = false
	m, read := m.detail()
	old := read()
	next, do := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	next, _ = next.Update(do())
	next, _ = next.Update(old)
	next, _ = next.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	if why := next.(model).refuses(); why != "" {
		t.Errorf("right after ← went back to a part, the board takes no words: %s", why)
	}

	if want := []string{"press block:1 left"}; !slices.Equal(calls, want) {
		t.Errorf("the keys ask for %q, want %q", calls, want)
	}
}

// TestWordsBehindAFailedKey checks that the developer reads that their words were not sent, where the key before them
// failed.
func TestWordsBehindAFailedKey(t *testing.T) {
	var calls []string
	m := newModel(t.Context(), heard{calls: &calls, fails: errors.New("no longer asked")}, "")
	next, _ := m.took(looked{now: kiln.Now{Tabs: []kiln.TabNow{{Block: "block:1",
		Live: rex.Status{State: rex.Blocked, Kind: rex.Question}}}}})
	next, _ = next.Update(detailed{key: next.(model).key, asked: rex.Status{State: rex.Blocked, Kind: rex.Question}})
	next, do := next.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	for _, k := range []tea.Key{{Code: 'm', Text: "m"}, {Code: 'x', Text: "x"}, {Code: tea.KeyEnter}} {
		next, _ = next.Update(tea.KeyPressMsg(k))
	}

	next, _ = next.Update(do())
	if line := next.(model).line; !strings.Contains(line, "your words were not sent") {
		t.Errorf("the foot reads %q, want that the words were not sent", line)
	}
}

// TestWordsFollowTheKeyBeforeThem checks that words wait until the key before them has arrived. If that one failed,
// m brings them back, and what is for another session still goes there. A second quick key does nothing, since its
// question is not shown yet.
func TestWordsFollowTheKeyBeforeThem(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		fails error
		want  []string
		input string
	}{
		{nil, []string{"press alpha 1", "say alpha x", "say beta y"}, ""},
		{errors.New("no longer asked"), []string{"press alpha 1", "say beta y"}, "x"},
	} {
		tab := func(name string) kiln.TabNow {
			return kiln.TabNow{Block: name, Name: name, Live: rex.Status{State: rex.Blocked, Kind: rex.Question}}
		}

		d := newDesk(t, tab("alpha"), tab("beta"))
		d.repo = heard{calls: d.calls, fails: c.fails}
		d.read()
		for _, k := range []tea.Key{{Text: "1"}, {Text: "3"}, {Text: "m"}, {Text: "x"}, {Code: tea.KeyEnter}, {Text: "j"},
			{Text: "m"}, {Text: "y"}, {Code: tea.KeyEnter}} {
			next, _ := d.Update(tea.KeyPressMsg(k))
			d.model = next.(model)
		}

		next, _ := d.Update(d.first(d.sending[0].to.key)())
		d.model = next.(model)
		if c.fails != nil && !strings.Contains(d.line, "your words were not sent") {
			t.Errorf("the foot reads %q, want that the words were not sent", d.line)
		}

		for len(d.sending) > 0 {
			next, _ := d.Update(d.first(d.sending[0].to.key)())
			d.model = next.(model)
		}

		if !slices.Equal(*d.calls, c.want) {
			t.Errorf("where Press fails with %v, the sessions get %q, want %q", c.fails, *d.calls, c.want)
		}

		if d.to != nil {
			t.Error("the input opened by itself, and would take the next key")
		}

		d.press("k")
		d.press("m")
		if d.input.Value() != c.input {
			t.Errorf("where Press fails with %v, m brings back %q, want %q", c.fails, d.input.Value(), c.input)
		}
	}
}

func (h heard) Focus(_ context.Context, session, _ string) error {
	*h.calls = append(*h.calls, "focus "+session)
	return nil
}

func (heard) Now(context.Context) (kiln.Now, error) { return kiln.Now{}, nil }

func (h heard) Press(_ context.Context, session, key string, asked rex.Status, _ string) error {
	if asked.State != rex.Blocked {
		return errors.New("the board does not say what was asked")
	}

	*h.calls = append(*h.calls, "press "+session+" "+key)
	return h.fails
}

func (h heard) Say(_ context.Context, session, words string) error {
	*h.calls = append(*h.calls, "say "+session+" "+words)
	return h.deaf
}

func (h heard) Screen(context.Context, string) (string, error) { return h.screen, nil }

func (heard) Settle(context.Context) error { return nil }
