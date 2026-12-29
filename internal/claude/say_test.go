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

// TestSayLosesNoWords checks that kiln presses return only where that sends the words, and that the developer reads it
// where it did not. Return would otherwise allow a command, or answer with whatever choice is marked.
func TestSayLosesNoWords(t *testing.T) {
	was := maxDraw
	maxDraw = 200 * time.Millisecond

	t.Cleanup(func() { maxDraw = was })

	rule := strings.Repeat("─", 80) + "\n"
	input := func(text string) string {
		return "⏺ Done\n\n" + rule + "❯ " + text + "\n" + rule + "  auto mode on\n"
	}

	named := func(text string) string {
		return strings.Replace(input(text), rule, "────────── bugs-gone ─\n", 1)
	}

	const idle, asks, permits = `"state":"idle"`, `"state":"blocked","kind":"question"`,
		`"state":"blocked","kind":"permission"`
	// One stand-in serves all cases, so that they run side by side. Each tab has a folder with its status and its
	// screen, and with those that a paste leads to.
	tabs := t.TempDir()
	dir, log := rextest.Fake(t, `cd '`+tabs+`'
case "$1" in
all)
	sep=[
	for tab in block:*; do
		read -r status <"$tab/status" # no cat, since this runs for each tab at each look
		printf '%s{"block":"%s","records":[{"app":"claude-code",%s}]}' "$sep" "$tab" "$status"
		sep=,
	done
	echo ] ;;
screen) cat "$2/screen" ;;
send) mv "$3/status2" "$3/status"; mv "$3/screen2" "$3/screen" ;;
esac`)
	server := rex.NewServerOf(filepath.Join(dir, "rex"))

	for i, c := range []struct {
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
		{"a part", "three", asks, part, asks, strings.NewReplacer("❯ 1.", "  1.", "  3. Type something else", "❯ 3. three").
			Replace(part), true, true},
		{"a part with several choices", "no onions, but garlic", asks, part, asks, toppings, true, true},
		{"the submit step", "no onions", asks, lastStep, "", "", false, false},
		{"the submit step's own words", "submit answers", asks, lastStep, "", "", false, true},
		{"the words that go on from several choices", "Next", asks,
			strings.NewReplacer("❯ 3.", "  3.", "       Next", "  ❯    Next").Replace(toppings), "", "", false, true},
		{"a step that a key has just led to", "no onions", asks, part, asks, lastStep, true, false},
		{"a question that the screen does not show yet", "three", asks, input(""), "", "", false, false},
		{"a permission", "no", permits, allow, "", "", false, false},
		{"a permission that the screen does not show yet", "no", permits, input(""), "", "", false, false},
		{"a permission that comes with the words", "no", idle, input(""), permits, allow, true, false},
		{"a permission that the status does not say yet", "no", idle, input(""), idle, allow, true, false},
		{"a word of the submit step", "Submit", asks, part, asks, lastStep, true, false},
		{"a word of the marked choice", "One", asks, part, asks, part, true, false},
		{"a text with a blank line", "no onions, but\n\ngarlic", asks, part, asks, toppings, true, true},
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
		block := fmt.Sprint("block:tab-", i)
		put(t, tabs, block+"/status", c.status)
		put(t, tabs, block+"/screen", c.screen)
		put(t, tabs, block+"/status2", c.status2)
		put(t, tabs, block+"/screen2", c.after)
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			err := Say(t.Context(), server, block, c.words)
			ran, readErr := os.ReadFile(log)
			if readErr != nil && !os.IsNotExist(readErr) {
				t.Fatal(readErr)
			}

			pasted := strings.Contains(string(ran), "send -s "+block+" ")
			pressed := strings.Contains(string(ran), "send-key -s "+block+" ")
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
