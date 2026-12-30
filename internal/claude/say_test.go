package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
)

// TestSayLeadsOn checks that a session goes on once words answered all that it asked, and that the caller hears what is
// still open before that. The caller sees no screen, so no step may wait for a key.
func TestSayLeadsOn(t *testing.T) {
	drawFast(t)

	typed := strings.NewReplacer("❯ 1.", "  1.", "  3. Type something else", "❯ 3. three").Replace(part)
	leaves := strings.NewReplacer("❯ 3.", "  3.", "       Next", "  ❯    Next").Replace(toppings)
	alone := strings.NewReplacer("Count ✔   Toppings ✔   Submit", "Toppings", "Next", "Submit").Replace(leaves)
	another := strings.Replace(part, "How many?", "Which size?", 1)
	cancels := strings.NewReplacer("❯ 1.", "  1.", "  2.", "❯ 2.").Replace(lastStep)
	partSkipped := strings.Replace(lastStep, "basil", "Not answered", 1)

	for _, c := range []struct {
		name    string
		screens []string // the first, and what the words and each key lead to
		asks    string
		keys    int
		fails   bool
	}{
		{"the last of two questions", []string{part, typed, lastStep, works}, "", 2, false},
		{"the first of two questions", []string{part, typed, another}, Part(another), 1, false},
		{"a screen that is empty as the next question comes", []string{part, typed, "", another}, Part(another), 1, false},
		{"a screen that never shows what came of the words", []string{part, typed, typed}, "", 1, true},
		{"several choices, as the last question", []string{part, typed, leaves, lastStep, works}, "", 3, false},
		{"several choices, as the only question", []string{part, typed, alone, works}, "", 2, false},
		{"a question while another was skipped", []string{part, typed, partSkipped, works}, "Ask  Count ✔   Toppings ✔   Submit\n\n" +
			"  Count:     2\n  Toppings:  Not answered\n\n" + sendsOff, 1, false},
		{"a last step where a person marked Cancel", []string{part, typed, cancels, works}, Part(cancels), 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var moments []moment

			for _, screen := range c.screens {
				status := asking
				if screen == works {
					status = working
				}

				moments = append(moments, moment{status, screen})
			}

			server, log := playTab(t, moments...)

			asks, err := Say(t.Context(), server, "block:1", "three")
			if (err != nil) != c.fails || asks != c.asks {
				t.Errorf("Say returns %q (%v), want %q, and an error: %t", asks, err, c.asks, c.fails)
			}

			ran, err := os.ReadFile(log)
			if keys := strings.Count(string(ran), "send-key "); err != nil || keys != c.keys {
				t.Errorf("Say pressed %d keys (%v), want %d", keys, err, c.keys)
			}
		})
	}
}

// TestSayLosesNoWords checks that kiln presses return only where that sends the words, and that the developer reads it
// where it did not. Return would otherwise allow a command, or answer with whatever choice is marked.
func TestSayLosesNoWords(t *testing.T) {
	drawFast(t)

	rule := strings.Repeat("─", 80) + "\n"
	input := func(text string) string {
		return "⏺ Done\n\n" + rule + "❯ " + text + "\n" + rule + "  auto mode on\n"
	}

	named := func(text string) string {
		return strings.Replace(input(text), rule, "────────── bugs-gone ─\n", 1)
	}

	const idle, permits = `"state":"idle"`, `"state":"blocked","kind":"permission"`

	for _, c := range []struct {
		name, words     string
		status, screen  string
		status2, after  string // once the words are pasted
		pasted, pressed bool
	}{
		{"the input", "no garlic", idle, input(""), idle, input("no garlic"), true, true},
		{"the input of a named session", "no garlic", idle, named(""), idle, named("no garlic"), true, true},
		{"other words in the input", "no garlic", idle, input("no onions"), idle, input("no onionsno garlic"), true, true},
		{"words that wrap", "no onions, and no garlic", idle, input(""), idle, input("no onions, and\n  no garlic"), true,
			true},
		{"a long text", strings.Repeat("no garlic\n", 9), idle, input(""), idle, input("[Pasted text #1 +9 lines]"), true,
			true},
		{"words that an earlier try pasted", "no onions, and no garlic", idle, named("no onions, and\n  no garlic"), "", "",
			false, true},
		{"a part", "three", asking, part, asking, strings.NewReplacer("❯ 1.", "  1.", "  3. Type something else",
			"❯ 3. three").Replace(part), true, true},
		{"a part with several choices", "no onions, but garlic", asking, part, asking, toppings, true, true},
		{"the submit step", "no onions", asking, lastStep, "", "", false, false},
		{"a step that a key has just led to", "no onions", asking, part, asking, lastStep, true, false},
		{"a question that the screen does not show yet", "three", asking, input(""), "", "", false, false},
		{"a permission", "no", permits, allow, "", "", false, false},
		{"a permission that the screen does not show yet", "no", permits, input(""), "", "", false, false},
		{"a permission that comes with the words", "no", idle, input(""), permits, allow, true, false},
		{"a permission that the status does not say yet", "no", idle, input(""), idle, allow, true, false},
		{"a word of the submit step", "Submit", asking, part, asking, lastStep, true, false},
		{"a word of the marked choice", "One", asking, part, asking, part, true, false},
		{"a text with a blank line", "no onions, but\n\ngarlic", asking, part, asking, toppings, true, true},
		{"a text with a mark in it", "no\n❯ garlic", idle, input(""), idle, input("no\n  ❯ garlic"), true, true},
		{"a text that is taller than the input", "no garlic, no onions", idle, input(""), idle,
			"─── ↑ 1 more ──────── bugs-gone ─\n  no onions\n" + rule + "  auto mode on\n", true, true},
		{"a command for the shell", "!ls", idle, input(""), "", "", false, false},
		{"an input that takes a command", "ls", idle, strings.Replace(strings.Replace(input(""), "❯", "!", 1), rule,
			"────────── add more tests ─\n", 1), "", "", false, false},
		{"a suggestion", "run the tests", idle, input("\x1b[0m\x1b[2mrun the tests\x1b[0m"), idle, input("run the tests"),
			true, true},
		{"the end of a long text", "no garlic", idle, "─── ↑ 1 more ──────── bugs-gone ─\n  garlic\n" + rule, "", "", false,
			false},
		{"a long text that an earlier try pasted", strings.Repeat("no garlic\n", 9), idle,
			input("[Pasted text #1 +9 lines]"), "", "", false, false},
		{"a status line with a mark", "no", idle, input("") + "  ❯ main\n", idle, input("no") + "  ❯ main\n", true, true},
		{"a menu", "no", idle, models, "", "", false, false},
		{"a menu that comes with the words", "no", idle, input(""), idle, models, true, false},
		{"no words", "  ", idle, input(""), "", "", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			moments := []moment{{c.status, c.screen}}
			if c.pasted {
				moments = append(moments, moment{c.status2, c.after})
			}

			server, log := playTab(t, append(moments, moment{working, works})...)

			_, err := Say(t.Context(), server, "block:1", c.words)
			ran, readErr := os.ReadFile(log)
			if readErr != nil && !os.IsNotExist(readErr) {
				t.Fatal(readErr)
			}

			pasted := strings.Contains(string(ran), "send -s block:1 ")
			pressed := strings.Contains(string(ran), "send-key -s block:1 ")
			if pasted != c.pasted || pressed != c.pressed || (err == nil) != c.pressed {
				t.Errorf("Say returns %v, words pasted: %t, want %t, and return pressed: %t, want %t", err, pasted,
					c.pasted, pressed, c.pressed)
			}
		})
	}
}

// TestUnsaid checks that what an earlier try left in the input is not pasted again.
func TestUnsaid(t *testing.T) {
	for _, c := range []struct{ words, held, want string }{
		{"no garlic", "", "no garlic"},
		{"no garlic", "no\n  garlic", ""},
		{"no garlic, please", "no garlic", ", please"},
		{"no garlic", "no onions", "no garlic"},
	} {
		if got := unsaid(c.words, c.held); got != c.want {
			t.Errorf("of %q, %q is left where the input holds %q, want %q", c.words, got, c.held, c.want)
		}
	}
}

// lastStep and part are what Claude Code 2.1.358 shows at the end of a question's tab.
const (
	lastStep = `❯ Ask me how many, and which toppings.

────────────────────────────────────────────────────────────────────────────────
  Ask  Count ✔   Toppings ✔   Submit

  Count:     2
  Toppings:  basil

  ❯ 1. Submit answers
    2. Cancel

  ↑/↓ to navigate · ←/→ to switch · enter to select · esc to cancel
`
	part = `────────────────────────────────────────────────────────────────────────────────
  Ask  Count   Toppings   Submit

  How many?
  ❯ 1. One
       A single one.
    2. Two
       Two of them.
    3. Type something else

  ↑/↓ to navigate · ←/→ to switch · enter to select · esc to cancel
`
	// toppings is a part that takes several choices, with words pasted into it.
	toppings = `────────────────────────────────────────────────────────────────────────────────
  Ask  Count ✔   Toppings ✔   Submit

  Which toppings?
    1. [ ] Basil
    2. [ ] Onion
  ❯ 3. [✔] no onions, but
           garlic
       Next

  ↑/↓ to navigate · enter to confirm · ctrl+g to edit in Nvim · esc to cancel
`
	// allow is a permission where the developer pressed tab, once words were pasted.
	allow = `────────────────────────────────────────────────────────────────────────────────
 Bash command

 touch made.txt

 Do you want to proceed?
 ❯ 1. Yes, no
   2. Yes, and always allow access to shop from this project
   3. No

 esc to cancel
`
	// models is what /model shows, while the session says that it is idle.
	models = `▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔
  Select model

    1.  Default (recommended)
  ❯ 2.  Haiku

  ↑/↓ to navigate · enter to save · esc to cancel
`
)

// These are statuses of a [moment], and a screen of a session at work.
const (
	asking  = `"state":"blocked","kind":"question"`
	working = `"state":"working"`
	works   = "⏺ I add them.\n"
)

// moment is what a tab says and shows until something changes it.
type moment struct {
	status string // as Rex has it in JSON
	screen string
}

// drawFast has kiln wait less for what Claude Code draws, until the test ends.
func drawFast(t *testing.T) {
	t.Helper()

	was := maxDraw
	maxDraw = 200 * time.Millisecond

	t.Cleanup(func() { maxDraw = was })
}

// playTab stands in for Rex with one tab, block:1, that belongs to the test alone. Words and keys each lead to the next
// moment, and so does a look at an empty screen, since the next look finds it drawn. The calls are written to log.
func playTab(t *testing.T, moments ...moment) (server *rex.Server, log string) {
	t.Helper()

	tab := t.TempDir()
	for i, m := range moments {
		put(t, tab, fmt.Sprint(i, ".status"), m.status+"\n")
		put(t, tab, fmt.Sprint(i, ".screen"), m.screen)
	}

	put(t, tab, "at", "0\n")
	dir, log := rextest.Fake(t, `cd '`+tab+`'
read -r at <at
case "$1" in
all)
	read -r status <"$at.status"
	echo '[{"block":"block:1","records":[{"app":"`+App+`",'"$status"'}]}]' ;;
screen)
	cat "$at.screen"
	[ -s "$at.screen" ] || echo $((at + 1)) >at ;;
send|send-key) echo $((at + 1)) >at ;;
esac`)

	return rex.NewServerOf(filepath.Join(dir, "rex")), log
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
