package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/fixture"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
)

// TestADropEndsTheWait checks that whoever waits for a job at work hears that the developer dropped it. The job leaves
// the book with the line that says so, and that line comes once.
func TestADropEndsTheWait(t *testing.T) {
	t.Parallel()
	top, env := project(t, "")
	fixture.Write(t, filepath.Join(top, ".git/kiln/book.json"),
		`{"jobs": {"vat": {"id": "vat", "from": "vat", "spec": true, "state": "working", "read": {}}}}`)

	got := sh(t, top, env, `kiln wait vat >"$OUT/wait" &
until [ -s "$OUT/wait" ]; do sleep 0.05; done
kiln drop vat
s=0; wait $! || s=$?; tail -n 1 "$OUT/wait"; echo $s; grep -c '"dropped"' .git/kiln/log.jsonl`)
	if want := "vat was dropped\n4\n1\n"; got != want {
		t.Errorf("kiln wait ends with %q, and then how often the log tells of it, want %q", got, want)
	}
}

// TestAnOrderIsNoWord checks that --after and --effort go to kiln wherever they stand, and never to the session as one
// of its words. An effort that Claude Code would not take starts nothing, and neither does an order for no named work.
func TestAnOrderIsNoWord(t *testing.T) {
	t.Parallel()

	for line, want := range map[string]string{
		"build tip --after web --after cart":      "tip | web cart | ",
		"build --after=web tip":                   "tip | web | ",
		"run bugs bugs/x.md Mind it. --after web": "bugs bugs/x.md Mind it. | web | ",
		"build tip --effort high --after web":     "tip | web | high",
		"run bugs bugs/x.md --effort=max Mind it": "bugs bugs/x.md Mind it |  | max",
		"build tip --effort hihg":                 "",
		"build tip --effort":                      "",
		"run bugs --effort high":                  "",
		"run bugs --after web":                    "",
		"run bugs bugs/x.md Mind it --after":      "",
		"build tip --after web cart":              "",
		"build --after web":                       "",
	} {
		got := ""

		if _, rest, err := parse(strings.Fields(line)); err == nil {
			words, o, _ := takeJobFlags(rest)
			got = strings.Join(words, " ") + " | " + strings.Join(o.After, " ") + " | " + o.Effort
		}

		if got != want {
			t.Errorf("kiln %s is read as %q, want %q", line, got, want)
		}
	}
}

// TestHelpIsNeverAName checks that whoever asks a command for help gets it, and that the command does not run. Words
// for a session still reach it where they speak of --help.
func TestHelpIsNeverAName(t *testing.T) {
	nowhere := t.TempDir() // a command that runs fails here

	for name, c := range commands {
		for _, args := range [][]string{{name, "--help"}, {name, "-h"}, {name, "jig", "--help"},
			{name, "jig", "lint", "--help"}} {
			if name == "" {
				args = args[1:]
			}

			want := c.most >= 0 || args[1] != "jig" || name == "run" && args[2] != "lint"
			if asksForHelp(args) != want {
				t.Errorf("kiln %s asks for help: %t, want %t", strings.Join(args, " "), !want, want)
			}

			if !want {
				continue
			}

			var out bytes.Buffer
			if err := run(t.Context(), nowhere, args, &out); err != nil || !strings.HasPrefix(out.String(), usage) {
				t.Errorf("kiln %s says %q (%v), want the usage", strings.Join(args, " "), out.String(), err)
			}
		}
	}
}

func TestMain(m *testing.M) { os.Exit(rextest.WithoutRex(m.Run)) }

// TestNamedWorkHearsTheWords checks that kiln run gives the session all the words after the work that it names.
func TestNamedWorkHearsTheWords(t *testing.T) {
	t.Parallel()
	top, env := project(t, promptClaude)
	sh(t, top, env, "kiln init")
	fixture.Write(t, filepath.Join(top, "bugs/a.md"), "# A\n")
	fixture.Write(t, filepath.Join(top, "bugs/b.md"), "# B\n")
	sh(t, top, env, "git add --all; git commit --quiet -m 'docs(bugs): report two'")
	sh(t, top, env, "kiln run bugs bugs/b.md 'Leave the counter' to ready-ticket.")

	const want = "Fix the bug reported in bugs/b.md.\n\nLeave the counter to ready-ticket.\n\n"

	var told string

	waitFor(t, env, "a session", func() bool {
		text, err := os.ReadFile(filepath.Join(out(env), "prompt"))
		told = string(text)

		return err == nil
	})

	if !strings.HasPrefix(told, want) {
		t.Errorf("the session is told %q, want it to begin with %q", told, want)
	}
}

// TestNothingOutlivesAProject checks that a kiln which a test left running ends with that test, though what started it is
// gone.
func TestNothingOutlivesAProject(t *testing.T) {
	t.Parallel()

	var left int

	started := t.Run("project", func(t *testing.T) {
		top, env := project(t, "")

		// Once it has opened the repository, which makes the folder, it waits a minute before it closes tabs.
		said := sh(t, top, env, `kiln tick "" >"$OUT/tick" 2>&1 & echo $!
until [ -d .git/kiln ]; do sleep 0.05; done`)

		var err error
		if left, err = strconv.Atoi(strings.TrimSpace(said)); err != nil {
			t.Fatal(err)
		}
	})

	if !started {
		return
	}

	// ps prints nothing for one that is gone. One that ended is a Z until the system has taken note.
	stat, _ := exec.CommandContext(t.Context(), "ps", "-o", "stat=", "-p", strconv.Itoa(left)).Output()
	if len(stat) > 0 && stat[0] != 'Z' {
		_ = unix.Kill(left, unix.SIGKILL)

		t.Error("the kiln still runs")
	}
}

// TestOffComesFirst checks that kiln off works as the first command of kiln's in a clone.
func TestOffComesFirst(t *testing.T) {
	top := repository(t)
	fixture.Write(t, top+"/.kiln/monitors/tidy.md", "Tidy up.\n")
	sh(t, top, cleanEnv(), "git add --all; git commit --quiet -m first")

	if err := run(t.Context(), top, []string{"off", "tidy"}, io.Discard); err != nil {
		t.Error(err)
	}
}

// TestOffWhereKilnCannotWork checks that kiln off gets past what the other commands need. Otherwise nothing would stop
// the schedule of a repository whose main has another name by now.
func TestOffWhereKilnCannotWork(t *testing.T) {
	top := repository(t)
	sh(t, top, cleanEnv(), "git commit --quiet --allow-empty -m first; git branch -m trunk")

	for command, want := range map[string]string{
		"off": "main holds no .kiln/monitors/bugs.md",
		"on":  "no commit there",
	} {
		err := run(t.Context(), top, []string{command, "bugs"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("kiln %s bugs gives %v, want %q in it", command, err, want)
		}
	}
}

// TestTheirStatusLineNeedsNoKiln checks that the developer sees their own status line in a session of kiln's, and what
// it ended with, also where kiln cannot count the cost.
func TestTheirStatusLineNeedsNoKiln(t *testing.T) {
	t.Parallel()
	top, env := project(t, "")
	fixture.Write(t, filepath.Join(top, "own/settings.json"),
		`{"statusLine": {"type": "command", "command": "sed s/^/mine:/; exit 3"}}`)
	sh(t, top, env, "rm -rf .git")

	const says = `{"session_id":"s1"}`

	got := sh(t, top, env, `s=0; echo '`+says+`' | CLAUDE_CONFIG_DIR=own kiln statusline 2>/dev/null || s=$?; echo $s`)
	if want := "mine:" + says + "\n3\n"; got != want {
		t.Errorf("their status line shows %q, want %q", got, want)
	}
}

// TestWaitSaysHowAJobEnded checks what an agent hears of a job until it is over, also after an accept. A script has to
// tell a landing from all else. Nothing it reads of ready work may lead an agent to accept that. No stand-in plays Rex,
// since none of this may need it.
func TestWaitSaysHowAJobEnded(t *testing.T) {
	t.Parallel()
	top, env := project(t, "")

	const at = `"at":"2026-01-02T03:04:05Z"`
	fixture.Write(t, filepath.Join(top, ".git/kiln/log.jsonl"), `{`+at+`,"what":"started","job":"cart"}
{`+at+`,"what":"landed","job":"cart","reports":["The cart is there. It holds <b>two</b>.\n\nMore."]}
{`+at+`,"what":"started","job":"tax"}
{`+at+`,"what":"dropped","job":"tax"}
{`+at+`,"what":"started","job":"fee"}
{`+at+`,"what":"done","job":"fee","reports":["There is one."]}
`)
	fixture.Write(t, filepath.Join(top, ".git/kiln/book.json"), `{"jobs": {"vat": {"id": "vat", "state": "ready", "read": {},
"note": "Changes tax.go, which you want to see first.", "reports": ["Land it with kiln accept vat."]}}}`)

	for job, want := range map[string]string{
		"cart": "cart landed: The cart is there.\n  says: It holds <b>two</b>.\n  says: More.\n" +
			"  the whole report is in .git/kiln/log.jsonl\n0\n",
		"tax":  "tax was dropped\n4\n",
		"fee":  "fee ended with nothing to land: There is one.\n4\n",
		"none": "kiln: no job is named none. The jobs are vat\n1\n",
	} {
		if got := sh(t, top, env, "s=0; kiln wait "+job+" || s=$?; echo $s"); got != want {
			t.Errorf("kiln wait %s says %q, want %q", job, got, want)
		}
	}

	fixture.Write(t, filepath.Join(top, ".git/kiln/next.json"), `{"jobs": {}}`)

	got := sh(t, top, env, `kiln wait vat >"$OUT/wait" &
until [ -s "$OUT/wait" ]; do sleep 0.05; done
echo '{`+at+`,"what":"landed","job":"vat","reports":["Land it with kiln accept vat.", "The tax is there."]}' >>.git/kiln/log.jsonl
mv .git/kiln/next.json .git/kiln/book.json
s=0; wait $! || s=$?; cat "$OUT/wait"; echo $s`)
	if want := "vat waits for the developer to look at its work: Changes tax.go, which you want to see first.\n" +
		"  session says: Land it with kiln accept vat.\nvat landed: The tax is there.\n" +
		"  the whole report is in .git/kiln/log.jsonl\n0\n"; got != want {
		t.Errorf("kiln wait says %q of work that the developer accepts meanwhile, want %q", got, want)
	}

	line, _, _ := strings.Cut(sh(t, top, env, `kiln events --json --since 999999h >"$OUT/events" &
until [ -s "$OUT/events" ]; do sleep 0.05; done; kill $!; cat "$OUT/events"`), "\n")

	var e book.Event
	if err := json.Unmarshal([]byte(line), &e); err != nil || len(e.Reports) != 1 || !strings.HasSuffix(e.Reports[0], "\n\nMore.") {
		t.Errorf("the first line of kiln events --json is %q (%v), want the whole report on cart", line, err)
	}
}

// TestWhoReadsGetsTheirForm checks that a person at a terminal gets the layout, with color unless they want none, and
// that an agent gets fewer words, also in a terminal.
func TestWhoReadsGetsTheirForm(t *testing.T) {
	t.Parallel()

	e := book.Event{What: string(job.Landed), Job: "cart", Reports: []string{"The cart is there."}}
	for _, c := range []struct {
		name            string
		terminal        bool
		env             string
		layout, colored bool
	}{
		{"a person", true, "", true, true},
		{"one who wants no color", true, "NO_COLOR", true, false},
		{"an agent", true, "AI_AGENT", false, false},
		{"a pipe", false, "", false, false},
	} {
		text := eventText(e, c.terminal, 80, func(name string) string {
			if name == c.env {
				return "1"
			}

			return ""
		})

		if strings.Contains(text, "✓") != c.layout || strings.Contains(text, "\x1b") != c.colored {
			t.Errorf("%s gets %q, want the layout: %t, in color: %t", c.name, text, c.layout, c.colored)
		}
	}
}
