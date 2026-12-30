package board

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// TestAFailureStaysUntilRead checks that the developer reads that words to one session failed, though they were writing
// to another that takes none.
func TestAFailureStaysUntilRead(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"), asks("beta", "b"))
	d.repo = heard{calls: d.calls, deaf: errors.New("no input")}
	d.press("j")
	d.press("m")
	d.press("x")

	next, do := d.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, k := range []tea.Key{{Text: "k"}, {Text: "m"}} {
		next, _ = next.Update(tea.KeyPressMsg(k))
	}

	next, _ = next.Update(do())
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if foot := ansi.Strip(next.(model).foot()); !strings.Contains(foot, "your words were not sent") {
		t.Errorf("the foot reads %q, want that the words were not sent", foot)
	}
}

// TestAfterMOrSlashNoLetterIsAKey checks that what follows m or / is words, whatever the board shows as it is pressed.
// Each letter would otherwise be a key, and a 1 would allow a command.
func TestAfterMOrSlashNoLetterIsAKey(t *testing.T) {
	t.Parallel()

	ls := asks("alpha", "approve Bash: ls")

	for name, before := range map[string]func(d *desk){
		"a permission": func(*desk) {},
		"a session that left": func(d *desk) {
			d.look(asks("alpha", "approve Bash: ls"), asks("beta", "b"))
			d.press("j")
			d.look(ls)
		},
		"the help": func(d *desk) { d.press("?") },
		"a last step": func(d *desk) {
			d.look(kiln.TabNow{Block: "alpha", Name: "alpha", Live: rex.Status{State: rex.Blocked, Kind: rex.Question}})
			d.repo = heard{calls: d.calls, screen: claudetest.SubmitStep}
		},
		"a monitor": func(d *desk) {
			next, _ := d.showLook(looked{now: kiln.Now{Monitors: []kiln.MonitorNow{{Name: "bugs"}}}})
			d.model = next.(model)
		},
		"a question of the board": func(d *desk) {
			next, _ := d.showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{{ID: "a", State: job.Ready}}}})
			d.model = next.(model)
			d.read()
			d.left = nil // as if the developer had chosen the job
			d.press("x")

			if d.sure == nil {
				panic("x asks nothing")
			}
		},
	} {
		for first, want := range map[string]string{"m": "›\n 1yq", "/": "\n / 1yq"} {
			t.Run(name+" and "+first, func(t *testing.T) {
				t.Parallel()
				d := newDesk(t, ls)
				d.read()
				before(d)
				d.read()

				for _, key := range []string{first, "1", "y", "q"} {
					d.press(key)
				}

				if text := ansi.Strip(d.draw()); len(*d.calls) > 0 || !strings.Contains(text, want) {
					t.Errorf("after %s, 1yq asks for %q, and the board shows:\n%s", first, *d.calls, text)
				}
			})
		}
	}
}

// TestAllOfAMessageShows checks that the developer sees all of a message of a few sentences, in a pane of any width. Of
// one that is too long for the pane, they see where they write. The board fits its pane throughout.
func TestAllOfAMessageShows(t *testing.T) {
	t.Parallel()

	const message = "Start with the refunds, since the shop loses money on them each day. A refund returns what was " +
		"paid, less what earlier refunds of that order returned. Leave the gift cards for later, and tell me first " +
		"if a test has to change."

	for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 12}, {Width: 80, Height: 24},
		{Width: 200, Height: 12}} {
		t.Run(fmt.Sprint(size.Width), func(t *testing.T) {
			t.Parallel()
			d := newDesk(t)
			update := func(msg tea.Msg) {
				next, _ := d.Update(msg)
				d.model = next.(model)
			}

			shows := func(when, want string) {
				t.Helper()

				text := ansi.Strip(d.draw())
				if !strings.Contains(strings.Join(strings.Fields(text), " "), want) {
					t.Errorf("%s, the board does not show %q:\n%s", when, want, text)
				}

				if w, h := lipgloss.Size(text); w > size.Width || h != size.Height {
					t.Errorf("%s, the board takes %d columns and %d rows, want %v:\n%s", when, w, h, size, text)
				}
			}

			update(looked{now: kiln.Now{Jobs: []kiln.JobNow{{Open: true, ID: "alpha", Block: "alpha",
				State: job.Asks, Reports: []string{"Which one is first?"}}, {Open: true, ID: "beta", Block: "beta",
				State: job.Asks}}}})

			d.shown = detailed{of: d.rows[0], text: "a line\nanother"}

			update(tea.WindowSizeMsg{Width: 120, Height: 40})
			d.press("m")

			for _, letter := range message {
				d.press(string(letter))
			}

			update(size)
			shows("once the message is written", message)
			update(tea.PasteMsg{Content: strings.Repeat(" and so on", 500) + " to the end"})
			shows("after a long paste", "to the end")
			d.press("esc")
			d.press("j")
			d.press("m")
			shows("in a message to another session", "to beta ›")
			d.press("esc")
			d.press("k")
			d.press("m")
			shows("once it is back", "to the end")
		})
	}
}

// TestNoRowForAClosedTab checks that words do not keep a session on the board whose tab is closed.
func TestNoRowForAClosedTab(t *testing.T) {
	t.Parallel()

	d := newDesk(t, atWork("alpha"))
	for _, key := range []string{"m", "x", "esc"} {
		d.press(key)
	}

	next, _ := d.showLook(looked{now: kiln.Now{}})
	if rows := next.(model).rows; len(rows) > 0 {
		t.Errorf("the board still holds %d rows", len(rows))
	}
}

// TestPastedWordsArrive checks that text which is pasted after m is sent as it stands.
func TestPastedWordsArrive(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"))
	d.press("m")
	next, _ := d.Update(tea.PasteMsg{Content: "two\nlines"})
	d.model = next.(model)
	d.press("enter")

	if want := []string{"say alpha two\nlines"}; !slices.Equal(*d.calls, want) {
		t.Errorf("a paste asks for %q, want %q", *d.calls, want)
	}
}

// TestSelectedWordsStandOut checks that the developer sees which words the next key would replace.
func TestSelectedWordsStandOut(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"))
	d.press("m")
	d.press("no garlic")

	next, _ := d.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	if text := next.(model).draw(); !strings.Contains(text, "\x1b[7mno garlic") {
		t.Errorf("ctrl+g selects all words, and nothing shows it: %q", text)
	}
}

// TestTheNextRowGetsNoKeyAfterWords checks that a key after words to a session that left does not answer another one.
// The developer has to see first that it took the place on the board.
func TestTheNextRowGetsNoKeyAfterWords(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		for _, open := range []bool{true, false} {
			d := newDesk(t, atWork("alpha"), asks("beta", "b"))
			d.press("j")

			now := kiln.Now{Tabs: []kiln.TabNow{asks("beta", "b")}}
			if open {
				now.Open = []string{"alpha"}
			}

			next, _ := d.showLook(looked{now: now})
			d.model = next.(model)
			d.read()
			d.press("m")
			d.press("esc")

			for range 2 {
				next, _ = d.showLook(looked{now: now})
				d.model = next.(model)
				d.read()
			}

			if d.press("1"); len(*d.calls) > 0 {
				t.Errorf("with alpha's tab open: %t, 1 asks for %q", open, *d.calls)
			}
		}
	})
}

// TestWordsAnswerNoQuestionUnread checks that words do not answer a question that the developer had no time to see,
// however it came up. Once they had, return sends the words.
func TestWordsAnswerNoQuestionUnread(t *testing.T) {
	t.Parallel()

	question := kiln.TabNow{Block: "alpha", Name: "alpha", Live: rex.Status{State: rex.Blocked, Kind: rex.Question,
		Says: "answer: Delete the old orders?"}}
	shows := func(d *desk, asked string) {
		d.repo = heard{calls: d.calls, screen: asked + "\n" + claudetest.Answers("Yes", "No")}
	}

	comesUp := func(d *desk) {
		shows(d, "Delete them?")
		d.look(question, atWork("beta"))
		d.read()
	}

	write := func(d *desk) {
		d.press("m")
		d.press("rename the flag")
	}

	for name, unread := range map[string]func(d *desk){
		"the board has no text of it yet": func(d *desk) {
			write(d)
			d.look(question, atWork("beta"))
		},
		"it came up as they wrote": func(d *desk) {
			write(d)
			comesUp(d)
		},
		"it came up before m brought the words back": func(d *desk) {
			write(d)
			d.press("esc")
			comesUp(d)
			d.press("m")
		},
		"it came up behind the help": func(d *desk) {
			write(d)
			d.press("esc")
			d.press("?")
			comesUp(d)
			d.pause()
			d.press("m")
		},
		"it came up behind the help, which another key closed": func(d *desk) {
			write(d)
			d.press("esc")
			d.press("?")
			comesUp(d)
			d.pause()
			d.press("esc")
			d.press("m")
		},
		"another session asks the same": func(d *desk) {
			write(d)
			d.press("esc")
			shows(d, "Delete them?")

			beta := question
			beta.Block, beta.Name = "beta", "beta"
			d.look(question, beta)
			d.press("j")
			d.read()
			d.pause()
			d.press("1")
			d.press("k")
			d.read()
			d.press("m")
		},
		"another part came up, and a key failed on it": func(d *desk) {
			shows(d, "Which orders?")
			d.look(question, atWork("beta"))
			d.read()
			d.pause()
			d.repo = heard{calls: d.calls, fails: errors.New("no longer asked")}
			d.press("1")
			write(d)
			comesUp(d)
		},
		"a click took it off the screen": func(d *desk) {
			write(d)
			comesUp(d)
			next, _ := d.Update(tea.MouseClickMsg{X: 3, Y: headRows + 4})
			d.model = next.(model)
			d.pause()
		},
		"another question came up after a key": func(d *desk) {
			first := question
			first.Live.Says = "answer: Which orders?"

			shows(d, "Which orders?")
			d.look(first, atWork("beta"))
			d.read()
			d.pause()
			d.press("1")
			write(d)
			comesUp(d)
		},
		"another part came up by itself": func(d *desk) {
			shows(d, "Which orders?")
			d.look(question, atWork("beta"))
			d.read()
			write(d)
			d.pause()
			comesUp(d)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				d := newDesk(t, atWork("alpha"), atWork("beta"))
				d.read()
				unread(d)
				d.press("enter")

				text := ansi.Strip(d.draw())
				if slices.Contains(*d.calls, "say alpha rename the flag") ||
					!strings.Contains(text, "alpha asks something now") ||
					!strings.Contains(text, "›\n rename the flag") {
					t.Errorf("the words went out as %q, or are gone, or nothing says why:\n%s", *d.calls, text)
				}

				d.press("esc")
				d.press("k")
				comesUp(d)
				d.pause()
				d.press("m")
				d.press("enter")

				if !slices.Contains(*d.calls, "say alpha rename the flag") {
					t.Errorf("once the question was there to see, return asks for %q", *d.calls)
				}
			})
		})
	}
}

// TestWordsAreForOneJob checks that words do not go to a later job of the same name.
func TestWordsAreForOneJob(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	look := func(started time.Time) {
		j := job.Facts{ID: "bugs", State: job.Working, Started: started}
		next, _ := d.showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{{Facts: j}}}})
		d.model = next.(model)
	}

	look(time.Unix(1, 0))
	d.press("m")
	d.press("x")
	look(time.Unix(2, 0))
	d.press("enter")

	if text := ansi.Strip(d.draw()); len(*d.calls) > 0 || !strings.Contains(text, "›\n x") {
		t.Errorf("the words went out as %q, or are gone:\n%s", *d.calls, text)
	}
}

// TestWordsCoverNoQuestion checks that a message of many lines leaves room for a question that it would answer.
func TestWordsCoverNoQuestion(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"))
	d.w, d.h = 80, 24
	d.press("m")
	next, _ := d.Update(tea.PasteMsg{Content: strings.Repeat("and so on\n", 40)})
	d.model = next.(model)
	d.repo = heard{calls: d.calls, screen: "Delete them?\n" + claudetest.Answers("Yes", "No")}
	d.look(kiln.TabNow{Block: "alpha", Name: "alpha", Live: rex.Status{State: rex.Blocked, Kind: rex.Question}})
	d.read()

	if text := ansi.Strip(d.draw()); !strings.Contains(text, "Delete them?") || !strings.Contains(text, "2. No") {
		t.Errorf("the board does not show the question:\n%s", text)
	}
}

// TestWordsGoByWhatTheirWriterSaw checks what text goes along with words, for the check in the session's tab. After a
// key that led on from it, that is none until the next part is there. The words go at once all the same.
func TestWordsGoByWhatTheirWriterSaw(t *testing.T) {
	t.Parallel()

	first, next := "Which size?\n"+claudetest.Answers("S", "L"), "Which color?\n"+claudetest.Answers("Red", "Blue")
	for _, c := range []struct {
		name, key, want string
		arrives, reads  bool // once the key arrived, and once the next part is there
		fails           error
	}{
		{"no key", "", first, true, false, nil},
		{"a key on its way", "1", "", false, false, nil},
		{"a key that arrived", "1", "", true, false, nil},
		{"a key whose part came up", "1", next, true, true, nil},
		{"a key that failed", "1", first, true, false, errors.New("no longer asked")},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var saw []string

			d := newDesk(t, kiln.TabNow{Block: "alpha", Name: "alpha", Live: rex.Status{State: rex.Blocked,
				Kind: rex.Question}})
			d.repo = heard{calls: d.calls, saw: &saw, screen: first, fails: c.fails}
			d.read()

			d.asked = time.Time{} // as if it had been there for a while
			if c.arrives && c.key != "" {
				d.press(c.key)
			}

			keys := []string{"m", "x", "enter"}
			if !c.arrives {
				keys = append([]string{c.key}, keys...)
			}

			for _, key := range keys {
				if key == "enter" && c.reads {
					d.repo = heard{calls: d.calls, saw: &saw, screen: next}
					d.read()
				}

				m, _ := d.Update(tea.KeyPressMsg(keyOf(key)))
				d.model = m.(model)
			}

			for len(d.sending) > 0 {
				m, _ := d.Update(d.sendNext("tab alpha")())
				d.model = m.(model)
			}

			if !slices.Equal(saw, []string{c.want}) {
				t.Errorf("the words go with %q, want %q", saw, c.want)
			}
		})
	}
}

// TestWordsReachASessionThatEndedItsTurn checks that words still go to a session which is no job once its turn ends,
// though it leaves the board then. Until they are sent, its row stays.
func TestWordsReachASessionThatEndedItsTurn(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"), atWork("beta"))
	d.press("m")
	d.press("x")
	d.look(atWork("beta"))
	d.press("esc")
	d.look(atWork("beta"))
	d.press("m")
	d.press("enter")

	if want := []string{"say alpha x"}; !slices.Equal(*d.calls, want) {
		t.Errorf("the words go out as %q, want %q", *d.calls, want)
	}

	if d.look(atWork("beta")); len(d.rows) != 1 {
		t.Errorf("the board holds %d rows, want alpha gone once its words are sent", len(d.rows))
	}
}

// TestWordsStayWithTheirSession checks that words which were not sent wait for m on their own session, and go to no
// other.
func TestWordsStayWithTheirSession(t *testing.T) {
	t.Parallel()

	d := newDesk(t, atWork("alpha"), atWork("beta"))
	for _, key := range []string{"m", "x", "esc", "j", "m", "y", "enter", "k", "m", "enter"} {
		d.press(key)
	}

	if want := []string{"say beta y", "say alpha x"}; !slices.Equal(*d.calls, want) {
		t.Errorf("the words go out as %q, want %q", *d.calls, want)
	}
}

// TestWordsThatFailJoinTheLine checks that words which a session did not take are there again with those that the
// developer has written to it since.
func TestWordsThatFailJoinTheLine(t *testing.T) {
	t.Parallel()

	for _, open := range []bool{true, false} {
		d := newDesk(t, atWork("alpha"))
		d.repo = heard{calls: d.calls, deaf: errors.New("no input")}
		d.press("m")
		d.press("x")
		next, do := d.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		d.model = next.(model)

		keys := []tea.Key{{Text: "m"}, {Text: "y"}}
		if !open {
			keys = append(keys, tea.Key{Code: tea.KeyEscape})
		}

		for _, k := range keys {
			next, _ = d.Update(tea.KeyPressMsg(k))
			d.model = next.(model)
		}

		next, _ = d.Update(do())
		d.model = next.(model)
		if !open {
			d.press("m")
		}

		if got := d.input.Value(); got != "x y" {
			t.Errorf("with the line open: %t, it holds %q, want both messages", open, got)
		}
	}
}

func atWork(name string) kiln.TabNow {
	return kiln.TabNow{Block: name, Name: name, Live: rex.Status{State: rex.Working}}
}
