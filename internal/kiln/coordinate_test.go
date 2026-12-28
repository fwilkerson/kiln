package kiln

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestAnotherSessionIsNotTheDeveloper checks that what a session tells the coordinator with kiln say does not count as
// the developer's word.
func TestAnotherSessionIsNotTheDeveloper(t *testing.T) {
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")

	err := r.book.Update(t.Context(), func(b *book.Book) error { b.Coordinator.Opened("block:1", ""); return nil })
	if err != nil {
		t.Fatal(err)
	}

	log := rextest.Fake(t, `case "$1" in
all) echo '`+tabThat(`"state":"idle"`)+`' ;;
screen) printf '`+claudetest.Input("")+`' ;;
esac`)

	t.Setenv(claude.InSession, "claude-code")

	_ = r.Say(t.Context(), "block:1", "ship it") // the stand-in shows no words, so Say fails in any case

	if calls, err := os.ReadFile(log); err != nil || !strings.Contains(string(calls), voice+"Another session says: ship it") {
		t.Errorf("rex gets %s (%v), want it told that a session says this", calls, err)
	}
}

// TestCoordinateKeepsOneConversation checks that the developer comes back to their coordinator for as long as they have
// not ended it, and to one conversation. A tab that they closed has ended it, and one that went with a restart of Rex
// has not.
func TestCoordinateKeepsOneConversation(t *testing.T) {
	const tab = `[{"block":"block:1","records":[{"app":"` + claude.App + `","state":"idle"}]}]`
	for _, c := range []struct {
		name, tabs, server string
		ends               bool // whether the developer typed /exit
		opens              bool
		session            string // with which the new tab goes on
	}{
		{"it is open", tab, "first", false, false, ""},
		{"its tab was closed", "[]", "first", false, true, ""},
		{"Rex restarted", "[]", "second", false, true, "mine"},
		{"it ended before Rex restarted", "[]", "second", true, true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
			t.Setenv("KILN_BLOCK", "block:1")
			rextest.Fake(t, `echo '{"instance_id":"first"}'`)

			if err := r.book.Update(t.Context(), func(b *book.Book) error {
				b.Coordinator.Opens("")
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("mine"))
			coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("another that it runs"))

			if c.ends {
				coordinatorHears(t, r, claudetest.Closes().In("mine"))
			}

			log := rextest.Fake(t, `case "$1" in
all) echo '`+c.tabs+`' ;;
server) echo '{"instance_id":"`+c.server+`"}' ;;
session) exit 3 ;;
run|new) echo '{"block_ids":["block:2"]}' ;;
esac`)

			if _, _, err := r.openCoordinator(t.Context(), settings.Config{}); err != nil {
				t.Fatal(err)
			}

			calls, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			if opens := strings.Contains(string(calls), CoordinatorEnv+"=1"); opens != c.opens {
				t.Errorf("a tab was opened: %t, want %t", opens, c.opens)
			}

			if want := "KILN_SESSION=" + c.session + " "; c.opens && !strings.Contains(string(calls), want) {
				t.Errorf("Rex is asked for %s, want %s in it", calls, want)
			}
		})
	}
}

// TestCoordinatorGetsTheDevelopersWords checks what a coordinator is handed for its notes: all that the developer typed
// since the last time that the notes changed after, and nothing that kiln or another session said. Where it goes on
// with a conversation, it is not asked for its notes.
func TestCoordinatorGetsTheDevelopersWords(t *testing.T) {
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	rextest.Fake(t, "echo '{}'")
	t.Setenv("KILN_BLOCK", "block:1")

	if err := r.book.Update(t.Context(), func(b *book.Book) error { b.Coordinator.Opens(""); return nil }); err != nil {
		t.Fatal(err)
	}

	hears := func(e claudetest.Event) string { return coordinatorHears(t, r, e.In("mine")) }
	hears(claudetest.Starts(claudetest.New))
	hears(claudetest.Prompted(voice + "a job landed"))
	hears(claudetest.Relayed("I would use tabs"))
	hears(claudetest.Stops("It is all in.\n\nShall I release on Tuesdays?"))
	hears(claudetest.Prompted("yes"))
	hears(claudetest.Answered("Euros"))
	coordinatorHears(t, r, claudetest.Prompted("not its own").In("another that it runs"))

	const first = "You had said: Shall I release on Tuesdays?\nThe developer: yes"
	if got := hears(claudetest.Starts(claudetest.Resumed)); strings.Contains(got, first) {
		t.Errorf("as it goes on, it hears %q, want nothing of its notes", got)
	}

	for _, when := range []string{"after a compaction", "once more, since the edit was refused"} {
		got := hears(claudetest.Starts(claudetest.Compacted))
		for _, want := range []string{first, "You had said: Question 1?\nThe developer: Euros"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s, it hears %q, want %q in it", when, got, want)
			}
		}

		for _, no := range []string{"a job landed", "tabs", "not its own"} {
			if strings.Contains(got, no) {
				t.Errorf("%s, it hears %q, which the developer did not type", when, no)
			}
		}
	}

	hears(claudetest.Prompted("no nested menus"))
	put(t, r.Top, settings.Notes, "Releases go out on Tuesdays.\n")

	if got := hears(claudetest.Starts(claudetest.Compacted)); strings.Contains(got, first) ||
		!strings.Contains(got, "no nested menus") {
		t.Errorf("once the notes changed, it hears %q, want only what came after they were asked for", got)
	}
}

// TestLongNotesAreToldOf checks that both the coordinator and the developer hear that the notes are too long, and that
// this keeps the coordinator from ending its turn only once.
func TestLongNotesAreToldOf(t *testing.T) {
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	rextest.Fake(t, "echo '{}'")

	if err := r.book.Update(t.Context(), func(b *book.Book) error { b.Coordinator.Opens(""); return nil }); err != nil {
		t.Fatal(err)
	}

	stops := claudetest.Stops("Done.").In("mine")
	coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("mine"))
	put(t, r.Top, settings.Notes, strings.Repeat("word ", 701))

	if got := coordinatorHears(t, r, stops); !claudetest.GoesOn(got) || !strings.Contains(got, `"systemMessage"`) ||
		!strings.Contains(got, "701 words") {
		t.Errorf("kiln answers %q, want the coordinator to go on, and both to hear of 701 words", got)
	}

	if got := coordinatorHears(t, r, stops); got != "" {
		t.Errorf("kiln answers the next turn with %q, want nothing", got)
	}

	got := coordinatorHears(t, r, claudetest.Starts(claudetest.Cleared).In("mine"))
	if !strings.Contains(got, `"systemMessage"`) || strings.Count(got, "701 words") != 2 {
		t.Errorf("as it starts, kiln answers %q, want both to hear of 701 words", got)
	}
}

// coordinatorHears gives kiln an event of the coordinator's tab, and returns its answer.
func coordinatorHears(t *testing.T, r *Repo, e claudetest.Event) string {
	t.Helper()

	var out bytes.Buffer
	if err := r.HookCoordinator(t.Context(), strings.NewReader(e.String()), &out); err != nil {
		t.Fatal(err)
	}

	return strings.ReplaceAll(out.String(), `\n`, "\n")
}
