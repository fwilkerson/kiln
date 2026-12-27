package kiln

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
)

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

// TestALostLookIsAnError checks that a call to rex that fails does not pass for a look at closed tabs.
func TestALostLookIsAnError(t *testing.T) {
	r, _ := repoWithJob(t)
	fakeRex(t, "exit 1")
	if now, err := r.Now(t.Context()); err == nil {
		t.Errorf("Now returns %d jobs and no error, though rex failed", len(now.Jobs))
	}
}

// TestLooksStartNoProcess checks that git and rex do not start again for each look of an open board. The board still
// sees what changed since the last one.
func TestLooksStartNoProcess(t *testing.T) {
	r, id := shop(t, Config{Gate: []string{"true"}, Ask: []string{"bugs/"}}, "")
	commit(t, r.Top, map[string]string{monitors + "/lint.md": "---\ncheck: true\n---\nFix it.\n"})
	err := r.update(t.Context(), func(b *book) error {
		b.Jobs[id].Block, b.Place = "block:1", "session:made"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	fakeRex(t, `case "$1" in
all) echo '[{"block":"block:2","dir":"`+r.Top+`","records":[{"app":"claude-code","state":"working"}]}]' ;;
clear) printf false ;;
screen) echo hello ;;
esac`)
	starts := countStarts(t, "git", "rex")
	look := func() Now {
		t.Helper()
		if err := r.Settle(t.Context()); err != nil {
			t.Fatal(err)
		}

		now, err := r.Now(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		if screen, err := r.Screen(t.Context(), "block:1"); err != nil || screen != "hello\n" {
			t.Fatalf("the tab shows %q (%v)", screen, err)
		}

		return now
	}

	if now := look(); len(now.Monitors) != 2 || len(now.Tabs) != 1 || len(now.Specs) != 0 {
		t.Fatalf("the first look finds %+v", now)
	}

	commit(t, r.Top, map[string]string{specs + "/café.md": "# Café\n"})
	// git compares the checkout with main once more after a change, and not again.
	put(t, r.Top, monitors+"/own.md", "mine\n")
	if now := look(); !slices.Equal(now.Lacking, []string{monitors + "/own.md"}) {
		t.Errorf("main lacks %q, want the new monitor", now.Lacking)
	}

	if err := r.update(t.Context(), func(b *book) error { b.log(Event{What: Passed}); return nil }); err != nil {
		t.Fatal(err)
	}

	before := starts()
	now := look()
	look()
	if n := starts() - before; n != 0 {
		t.Errorf("two more looks started git and rex %d times, want none", n)
	}

	if err := os.Remove(filepath.Join(r.Top, monitors, "own.md")); err != nil {
		t.Fatal(err)
	}

	if now := look(); len(now.Lacking) != 0 {
		t.Errorf("main lacks %q, though the new monitor is gone", now.Lacking)
	}

	want, err := git(t.Context(), r.Top, "log", "-1", "--format=%s", trunkRef)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasSuffix(now.Tip, " "+want) || !slices.Equal(now.Specs, []string{"café"}) || len(now.Log) != 1 {
		t.Errorf("the next look finds main at %q with the specs %q, and %d events", now.Tip, now.Specs, len(now.Log))
	}
}

// TestPressAnswersOnlyWhatWasAsked checks that a key reaches a session only while its status and its screen ask what
// the developer saw. The key would otherwise answer another question, or allow a command that nobody read.
func TestPressAnswersOnlyWhatWasAsked(t *testing.T) {
	r, _ := repoWithJob(t)
	const asking = part + "────────── bugs-gone ─\n" // as in each session that has a name
	const same = `{"app":"claude-code","state":"blocked","kind":"question","msg":"Which size?"}`
	saw := rex.Status{State: rex.Blocked, Kind: rex.Question, Says: "Which size?"}
	for _, c := range []struct {
		name, record string
		screen       string // where it is not what the developer saw
		sent         bool
	}{
		{"the same", same, "", true},
		{"another question", `{"app":"claude-code","state":"blocked","kind":"question","msg":"Which color?"}`, "", false},
		{"a permission", `{"app":"claude-code","state":"blocked","kind":"permission","msg":"Which size?"}`, "", false},
		{"nothing", `{"app":"claude-code","state":"working","msg":"Which size?"}`, "", false},
		{"the same as time goes by", same, "⏺ Running · 41s\n" + asking, true},
		{"another part of the question", same, strings.ReplaceAll(asking, "How many", "How large"), false},
		{"a request that the screen does not show yet", same, "⏺ Running\n", false},
		{"another program", `{"app":"cargo","state":"blocked","kind":"question","msg":"Which size?"}`, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			screen := filepath.Join(t.TempDir(), "screen")
			if err := os.WriteFile(screen, []byte(cmp.Or(c.screen, "⏺ Running\n"+asking)), 0o600); err != nil {
				t.Fatal(err)
			}

			log := fakeRex(t, `case "$1" in
all) echo '[{"block":"block:1","records":[`+c.record+`]}]' ;;
screen) cat '`+screen+`' ;;
send-key) : > '`+screen+`' ;;
esac`)
			err := r.Press(t.Context(), "block:1", "2", saw, "⏺ Running\n"+asking)
			ran, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}

			if sent := strings.Contains(string(ran), "send-key -s block:1 -b block:1 2"); sent != c.sent {
				t.Errorf("the key was sent: %t, want %t", sent, c.sent)
			}

			if (err == nil) != c.sent {
				t.Errorf("Press returns %v, want an error: %t", err, !c.sent)
			}
		})
	}
}

// TestSayLosesNoWords checks that kiln presses return only where that sends the words, and that the developer reads it
// where it did not. Return would otherwise allow a command, or answer with whatever choice is marked.
func TestSayLosesNoWords(t *testing.T) {
	was := drawn
	drawn = 200 * time.Millisecond
	t.Cleanup(func() { drawn = was })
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
	r, _ := repoWithJob(t)
	tabs := t.TempDir()
	log := fakeRex(t, `cd '`+tabs+`'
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
		ids := []string{fmt.Sprint("block:tab-", i)}
		if i == 0 {
			ids = append(ids, "job-0") // whose tab is told the same way
		}

		for _, id := range ids {
			block := "block:" + strings.TrimPrefix(id, "block:")
			put(t, tabs, block+"/status", c.status)
			put(t, tabs, block+"/screen", c.screen)
			put(t, tabs, block+"/status2", c.status2)
			put(t, tabs, block+"/screen2", c.after)
			err := r.update(t.Context(), func(b *book) error {
				b.Jobs[id] = &Job{ID: id, State: Working, Block: block}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Run(c.name+" in "+id, func(t *testing.T) {
				t.Parallel()
				err := r.Say(t.Context(), id, c.words)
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

// countStarts has a script stand before each program, and returns how often they started since.
func countStarts(t *testing.T, programs ...string) func() int {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "starts")
	for _, name := range programs {
		program, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}

		text := "#!/bin/sh\necho " + name + " >> '" + log + "'\nexec '" + program + "' \"$@\"\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		text, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}

		return strings.Count(string(text), "\n")
	}
}

// fakeRex has a script stand in for rex, and returns the file that its calls are written to. The script gets a request
// to [rex.Server] as arguments too, such as "screen block:1", and prints the answer.
func fakeRex(t *testing.T, script string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	text := `#!/bin/sh
answer() {
echo "$*" >> '` + log + `'
` + script + `
}
[ "$1 $2" = "do -e" ] || { answer "$@"; exit; }
out='` + dir + `'/out.$$
while read -r what id; do
	answer "$what" "$id" > "$out"
	echo "$what" $(wc -c < "$out")
	cat "$out"
	echo
done
`
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}
