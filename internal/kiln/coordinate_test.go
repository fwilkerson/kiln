package kiln

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestAnotherSessionIsNotTheDeveloper checks that what a session tells the coordinator with kiln say does not count as
// the developer's word.
func TestAnotherSessionIsNotTheDeveloper(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")

	err := r.book.Update(t.Context(), func(b *book.Book) error { b.Coordinator.Opened("block:1", ""); return nil })
	if err != nil {
		t.Fatal(err)
	}

	log := playRex(t, r, `case "$1" in
all) echo '`+tabThat(`"state":"idle"`)+`' ;;
screen) printf '`+claudetest.Input("")+`' ;;
esac`)

	r.setenv(claude.InSession, "claude-code")

	_, _ = r.Say(t.Context(), "block:1", "ship it") // the stand-in shows no words, so Say fails in any case

	if calls, err := os.ReadFile(log); err != nil || !strings.Contains(string(calls), voice+"Another session says: ship it") {
		t.Errorf("rex gets %s (%v), want it told that a session says this", calls, err)
	}
}

// TestCoordinateKeepsOneConversation checks that the developer comes back to their coordinator for as long as they have
// not ended it, and to one conversation. A tab that they closed has ended it, also where Rex restarted since, and one
// that went with a restart of Rex has not.
func TestCoordinateKeepsOneConversation(t *testing.T) {
	t.Parallel()

	const (
		tab    = `[{"block":"block:1","records":[{"app":"` + claude.App + `","state":"idle"}]}]`
		back   = `[{"block":"block:1","restored":true}]`
		closed = `[ "$1" != all ] && echo '{"instance_id":"first"}' || echo '[]'`
		stops  = "exit 1"
	)

	exits, ends := claudetest.Closes().In("mine"), claudetest.ClosesTab().In("mine")
	for _, c := range []struct {
		name, tabs, server string
		ends               claudetest.Event // how its session ended, or nil
		then               string           // what Rex does meanwhile
		opens              bool
		session            string // with which the new tab goes on
	}{
		{"it is open", tab, "first", nil, "", false, ""},
		{"its tab was closed", "[]", "first", nil, "", true, ""},
		{"its tab was closed before Rex restarted", "[]", "second", ends, closed, true, ""},
		{"Rex restarted", back, "second", ends, stops, true, "mine"},
		{"it ended before Rex restarted", "[]", "second", exits, "", true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
			r.endTime = 0
			r.setenv("KILN_BLOCK", "block:1")
			playRex(t, r, `echo '{"instance_id":"first"}'`)
			opens(t, r, "")
			coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("mine"))
			coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("another that it runs"))

			if c.ends != nil {
				playRex(t, r, c.then)
				coordinatorHears(t, r, c.ends)
			}

			calls := coordinates(t, r, c.tabs, c.server)
			if opens := strings.Contains(calls, CoordinatorEnv+"=1"); opens != c.opens {
				t.Errorf("a tab was opened: %t, want %t", opens, c.opens)
			}

			if want := `KILN_SETTINGS={"statusLine":`; c.opens && !strings.Contains(calls, want) {
				t.Errorf("the tab opens with %s, want %s in it, or kiln knows no cost", calls, want)
			}

			if want := "KILN_SESSION=" + c.session + " "; c.opens && !strings.Contains(calls, want) {
				t.Errorf("Rex is asked for %s, want %s in it", calls, want)
			}

			if c.tabs == back && !strings.Contains(calls, "block close -s block:1") {
				t.Error("the tab that Rex brought back stays beside the new one")
			}
		})
	}
}

// TestCoordinateRunsWhereItWasTyped checks that a coordinator runs in the tab at whose shell the developer typed the
// command, also where it goes on after a restart of Rex. No other tab opens, and none closes. Once it ended, kiln no
// longer takes the shell in that tab for a coordinator, and knows whether the developer ended it.
func TestCoordinateRunsWhereItWasTyped(t *testing.T) {
	t.Parallel()

	tells := func(e claudetest.Event) string {
		return `echo '` + e.In("mine").String() + `' | "$KILN" hook >/dev/null; `
	}
	starts := tells(claudetest.Starts(claudetest.New))

	for _, c := range []struct {
		name, before, does string // before is a session that was cut off
		server             string // the server of Rex where that was
		prompt, err        string
		next               string // the session with which the next one goes on
	}{
		{"the developer ends it", "", starts + tells(claudetest.Closes()), "", beginCoordinating, "", ""},
		{"Rex restarted", "mine", starts + tells(claudetest.Closes()), "first", goOnCoordinating, "", ""},
		{"kiln was killed", "mine", starts + tells(claudetest.Closes()), "second", goOnCoordinating, "", ""},
		{"it ends without a word", "", starts, "", beginCoordinating, "was cut off", "mine"},
		{"it breaks off", "", starts + "exit 1", "", beginCoordinating, "was cut off", "mine"},
		{"it never starts", "", "exit 1", "", beginCoordinating, "did not start", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
			r.endTime = 0
			r.setenv("REX_BLOCK", "block:1")
			r.setenv("KILN_JOB", "a job whose tab this was")
			opens(t, r, c.before)

			if err := r.book.Update(t.Context(), func(b *book.Book) error {
				b.Coordinator.TakesOver("block:1", c.server)
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			log := playRex(t, r, `case "$1" in
all) echo '[{"block":"block:1","restored":true}]' ;;
server) echo '{"instance_id":"second"}' ;;
session) exit 3 ;;
capture) echo 'No conversation found with session ID: an earlier one' ;;
esac`)
			saw := filepath.Join(t.TempDir(), "saw")
			config := settings.Config{Session: `echo "$KILN_BLOCK $KILN_JOB$KILN_PROMPT" >'` + saw + `'; ` + c.does}

			_, _, run, err := r.openCoordinator(t.Context(), config, "block:1")
			if err != nil || run == nil {
				t.Fatalf("the coordinator does not run where the command was typed (%v)", err)
			}

			if _, did, _, err := r.openCoordinator(t.Context(), config, "block:1"); err != nil ||
				!strings.Contains(did, "open already") {
				t.Errorf("beside it, another kiln coordinate says %q (%v)", did, err)
			}

			err = run()
			if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Errorf("it ends with the error %v, want %q in it", err, c.err)
			}

			if got, err := os.ReadFile(saw); err != nil || string(got) != "block:1 "+c.prompt+"\n" {
				t.Errorf("the session gets %q (%v), want its tab and %q", got, err, c.prompt)
			}

			ran, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			for call := range strings.Lines(string(ran)) {
				if strings.HasPrefix(call, "run ") || strings.HasPrefix(call, "new ") || strings.HasPrefix(call, "block close") {
					t.Errorf("kiln opens or closes a tab: rex %s", call)
				}
			}

			b, err := r.book.Read()
			if err != nil {
				t.Fatal(err)
			}

			if got := b.Coordinator.Block(); got != "" {
				t.Errorf("kiln still takes %s for the coordinator's tab", got)
			}

			if got := b.Coordinator.SessionToResume("second", true); got != c.next {
				t.Errorf("the next one goes on with %q, want %q", got, c.next)
			}
		})
	}
}

// TestCoordinateTriesAgain checks what follows a coordinator that did not start. One whose tab still asks something, such
// as whether to trust the folder, gets no second beside it. One that could not go on with its conversation gets it back
// the next time, unless Claude Code no longer has that or it failed twice.
func TestCoordinateTriesAgain(t *testing.T) {
	t.Parallel()

	const lost = "No conversation found with session ID: mine"
	for _, c := range []struct {
		name, said string // what the tab showed as Claude Code ended
		times      int    // how often it did
		opens      bool
		session    string
	}{
		{"it asks something", "", 0, false, ""},
		{"it failed", "claude: command not found", 1, true, "mine"},
		{"it failed again", "claude: command not found", 2, true, ""},
		{"its conversation is gone", lost, 1, true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
			r.setenv("KILN_BLOCK", "block:1")
			opens(t, r, "mine")

			if err := r.book.Update(t.Context(), func(b *book.Book) error {
				b.Coordinator.Opened("block:1", "first")
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			tabs := `[{"block":"block:1"}]`

			for range c.times {
				playRex(t, r, "echo '"+c.said+"'")
				coordinatorHears(t, r, claudetest.Dies())

				tabs = "[]"
			}

			calls := coordinates(t, r, tabs, "first")
			if opens := strings.Contains(calls, CoordinatorEnv+"=1"); opens != c.opens {
				t.Errorf("a tab was opened: %t, want %t", opens, c.opens)
			}

			if want := "KILN_SESSION=" + c.session + " "; c.opens && !strings.Contains(calls, want) {
				t.Errorf("Rex is asked for %s, want %s in it", calls, want)
			}
		})
	}
}

// TestCoordinatorGetsWhatWasSaid checks what a coordinator is handed for its notes: all that it and the developer said,
// up to the developer's last words, since the last time that it wrote them down. So a question is there also where
// jobs landed before its answer. Nothing is there that kiln or another session said. Where it goes on with a
// conversation, it is not asked for its notes.
func TestCoordinatorGetsWhatWasSaid(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, "echo '{}'")
	r.setenv("KILN_BLOCK", "block:1")

	opens(t, r, "")

	hears := func(e claudetest.Event) string { return coordinatorHears(t, r, e.In("mine")) }
	hears(claudetest.Starts(claudetest.New))
	hears(claudetest.Prompted(voice + "a job landed"))
	hears(claudetest.Relayed("I would use tabs"))
	hears(claudetest.Stops("It is all in.\n\nShall I release on Tuesdays?"))
	hears(claudetest.Prompted(voice + "another landed"))
	hears(claudetest.Stops("Nothing is being built now."))
	hears(claudetest.Prompted("yes"))
	hears(claudetest.Answered("Euros"))
	hears(claudetest.Stops("Shall I drop the menus?"))
	coordinatorHears(t, r, claudetest.Prompted("not its own").In("another that it runs"))
	coordinatorHears(t, r, claudetest.Stops("not its own either").In("another that it runs"))

	const first = "You: It is all in.\n\nShall I release on Tuesdays?\n\n---\nYou: Nothing is being built now.\n\n" +
		"---\nThe developer: yes"
	if got := hears(claudetest.Starts(claudetest.Resumed)); strings.Contains(got, first) {
		t.Errorf("as it goes on, it hears %q, want nothing of its notes", got)
	}

	for _, when := range []string{"after a compaction", "once more, since the edit was refused"} {
		got := hears(claudetest.Starts(claudetest.Compacted))
		for _, want := range []string{first, "You: Question 1?\n\n---\nThe developer: Euros"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s, it hears %q, want %q in it", when, got, want)
			}
		}

		for _, no := range []string{"landed", "tabs", "not its own", "drop the menus"} {
			if strings.Contains(got, no) {
				t.Errorf("%s, it hears %q, which neither said, or nobody has answered yet", when, no)
			}
		}
	}

	hears(claudetest.Stops("The edit was refused."))
	put(t, r.Top, settings.Notes, "Trimmed.\n") // which has nothing to do with what it was handed
	hears(claudetest.Stops("They are shorter."))

	if got := hears(claudetest.Starts(claudetest.Compacted)); !strings.Contains(got, first) {
		t.Errorf("after another change of the notes, it hears %q, want %q in it", got, first)
	}

	hears(claudetest.Prompted("no nested menus"))
	put(t, r.Top, settings.Notes, "Releases go out on Tuesdays.\n")
	hears(claudetest.Stops("It is written down."))

	got := hears(claudetest.Starts(claudetest.Compacted))
	if strings.Contains(got, first) || strings.Contains(got, "Euros") {
		t.Errorf("once the notes changed, it hears %q again", got)
	}

	for _, want := range []string{"You: Shall I drop the menus?", "The developer: no nested menus"} {
		if !strings.Contains(got, want) {
			t.Errorf("once the notes changed, it hears %q, want %q, which it was not handed before", got, want)
		}
	}
}

// TestCoordinatorHearsOfAListThatChanged checks that the coordinator is told what main's kiln.json allows by now, and
// where auto mode still goes by the list that the session started with.
func TestCoordinatorHearsOfAListThatChanged(t *testing.T) {
	t.Parallel()

	const (
		lets  = "The developer lets you do this unasked"
		none  = "The developer has listed nothing"
		stale = "Auto mode in this session"
	)

	for _, c := range []struct {
		name          string
		started, main []string
		want          []string // in this order
		not           string
	}{
		{"same", []string{"Push main"}, []string{"Push main"}, []string{lets, "- Push main"}, stale},
		{"same with a name of Claude Code's", []string{"$defaults"}, []string{"$defaults"}, []string{lets}, stale},
		{"first entry", nil, []string{"Push main"}, []string{lets, "- Push main", stale + " knows of no such list"}, none},
		{"other entry", []string{"Push main"}, []string{"Release"}, []string{lets, "- Release", stale, "- Push main"}, none},
		{"last entry gone", []string{"Push main"}, nil, []string{none, stale, "- Push main"}, lets},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _ := shop(t, settings.Config{Gate: []string{"true"}, Coordinator: settings.Coordinator{Allow: c.main}}, "")
			playRex(t, r, "echo '{}'")
			r.setenv("KILN_SETTINGS", r.sessionSettings(r.Top, c.started))
			opens(t, r, "")

			got := coordinatorHears(t, r, claudetest.Starts(claudetest.Compacted).In("mine"))
			if strings.Contains(got, c.not) {
				t.Errorf("it hears %q, want no %q in it", got, c.not)
			}

			rest := got
			for _, want := range c.want {
				_, after, found := strings.Cut(rest, want)
				if !found {
					t.Fatalf("it hears %q, want %q in it, in this order", got, c.want)
				}

				rest = after
			}
		})
	}
}

// TestCoordinatorKnowsWhatItMayDo checks that auto mode and the coordinator both get the developer's list, and that a
// compaction does not take it from the coordinator. Claude Code's own rules have to stay beside it.
func TestCoordinatorKnowsWhatItMayDo(t *testing.T) {
	t.Parallel()

	const may = "Accept a job's work with `kiln accept <job>`"

	dir := t.TempDir()
	put(t, dir, "new", claudetest.Starts(claudetest.New).In("mine").String())
	put(t, dir, "compacted", claudetest.Starts(claudetest.Compacted).In("mine").String())

	config := settings.Config{
		Gate:        []string{"true"},
		Coordinator: settings.Coordinator{Allow: []string{may}},
		Session: "cd '" + dir + `' && printf %s "$KILN_SETTINGS" >settings && "$KILN" hook <new >told-new && ` +
			`"$KILN" hook <compacted >told-compacted`,
	}
	r, _ := shop(t, config, "")
	r.setenv("REX_BLOCK", "block:1")
	playRex(t, r, `case "$1" in all) echo '[]' ;; server) echo '{"instance_id":"first"}' ;; esac`)

	_, _, run, err := r.openCoordinator(t.Context(), config, "block:1")
	if err != nil {
		t.Fatal(err)
	}

	_ = run() // which says that the session was cut off, as nobody ended it

	var got struct {
		AutoMode struct{ Allow []string }
	}
	if text, err := os.ReadFile(filepath.Join(dir, "settings")); err != nil || json.Unmarshal(text, &got) != nil ||
		!slices.Equal(got.AutoMode.Allow, []string{"$defaults", may}) {
		t.Errorf("auto mode gets %s (%v), want its own rules and %q", text, err, may)
	}

	for _, told := range []string{"told-new", "told-compacted"} {
		var answer struct {
			Output struct {
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if text, err := os.ReadFile(filepath.Join(dir, told)); err != nil || json.Unmarshal(text, &answer) != nil ||
			!strings.Contains(answer.Output.Context, "\n- "+may+"\n") {
			t.Errorf("%s holds %s (%v), want %q in it", told, text, err, may)
		}
	}
}

// TestLongNotesAreToldOf checks that both the coordinator and the developer hear that the notes are too long, and that
// this keeps the coordinator from ending its turn only once.
func TestLongNotesAreToldOf(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, "echo '{}'")

	opens(t, r, "")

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

// coordinates runs kiln coordinate where Rex has these tabs, and returns what it asked of Rex.
func coordinates(t *testing.T, r *Repo, tabs, server string) (calls string) {
	t.Helper()

	log := playRex(t, r, `case "$1" in
all) echo '`+tabs+`' ;;
server) echo '{"instance_id":"`+server+`"}' ;;
session) exit 3 ;;
run|new) echo '{"block_ids":["block:2"]}' ;;
esac`)

	if _, _, _, err := r.openCoordinator(t.Context(), settings.Config{}, ""); err != nil {
		t.Fatal(err)
	}

	text, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}

// coordinatorHears gives kiln an event of the coordinator's tab, and returns its answer.
func coordinatorHears(t *testing.T, r *Repo, e claudetest.Event) string {
	t.Helper()

	var out bytes.Buffer
	if err := r.HookCoordinator(t.Context(), strings.NewReader(e.String()), &out, inBrief); err != nil {
		t.Fatal(err)
	}

	return strings.ReplaceAll(out.String(), `\n`, "\n")
}

// inBrief is how the tests write news for the coordinator.
func inBrief(events []book.Event) (string, error) {
	var all []string
	for _, e := range events {
		all = append(all, e.Job+" "+e.What)
	}

	return strings.Join(all, ", "), nil
}

// opens has kiln's book say that the tab of the coordinator is about to open, with a session to go on with or "".
func opens(t *testing.T, r *Repo, session string) {
	t.Helper()

	err := r.book.Update(t.Context(), func(b *book.Book) error { b.Coordinator.Opens(session); return nil })
	if err != nil {
		t.Fatal(err)
	}
}
