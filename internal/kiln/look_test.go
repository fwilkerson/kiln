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

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestAClosedSessionSaysWhy checks that a job tells the reason where its session is closed during a look. The session's
// hook notes that just before the tab is gone.
func TestAClosedSessionSaysWhy(t *testing.T) {
	t.Parallel()
	r, id := repoWithJob(t)
	held := filepath.Join(r.Top, ".git/kiln/book.json")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block = "block:1" })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for name, look := range map[string]func() ([]JobNow, error){
		"the board": func() ([]JobNow, error) { now, err := r.Now(t.Context()); return now.Jobs, err },
		"a watch":   func() ([]JobNow, error) { jobs, _, err := r.eye().look(t.Context()); return jobs, err },
	} {
		t.Run(name, func(t *testing.T) {
			was, err := os.ReadFile(held)
			if err != nil {
				t.Fatal(err)
			}

			playRex(t, r, `[ "$1" != all ] || {
sed 's/"state": "working"/"state": "stuck"/' '`+held+`' > '`+held+`.closed'
mv '`+held+`.closed' '`+held+`'
}`)

			jobs, err := look()
			if err != nil {
				t.Fatal(err)
			}

			if got := jobs[0].Needs(); got != string(job.Stuck) {
				t.Errorf("the job needs the developer for %q, want %q", got, job.Stuck)
			}

			if err := os.WriteFile(held, was, 0o600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestALostLookIsAnError checks that a call to rex that fails does not pass for a look at closed tabs.
func TestALostLookIsAnError(t *testing.T) {
	t.Parallel()
	r, _ := repoWithJob(t)
	playRex(t, r, "exit 1")

	if now, err := r.Now(t.Context()); err == nil {
		t.Errorf("Now returns %d jobs and no error, though rex failed", len(now.Jobs))
	}
}

// TestLooksStartNoProcess checks that git and rex do not start again for each look of an open board. The board still
// sees what changed since the last one.
func TestLooksStartNoProcess(t *testing.T) {
	r, id := shop(t, settings.Config{Gate: []string{"true"}, Ask: []string{"bugs/"}}, "")
	commit(t, r.Top, map[string]string{settings.Monitors + "/lint.md": "---\ncheck: true\n---\nFix it.\n"})

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block = "block:1" })
		b.Place = "session:made"

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	playRex(t, r, `case "$1" in
all) echo '[{"block":"block:2","dir":"`+r.Top+`","records":[{"app":"`+claude.App+`","state":"working"}]}]' ;;
clear) printf false ;;
screen) echo hello ;;
esac`)
	t.Setenv("PATH", r.env.get("PATH")) // where the script stands in for rex
	starts := countStarts(t, "git", "rex")
	r.rex = rex.NewServer() // which finds the counter for rex first
	look := func() Now {
		t.Helper()

		if err := r.Settle(t.Context()); err != nil {
			t.Fatal(err)
		}

		now, err := r.Now(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		if screen, err := r.Screen(t.Context(), "block:1", 80, 24); err != nil || screen != "hello\n" {
			t.Fatalf("the tab shows %q (%v)", screen, err)
		}

		return now
	}

	if now := look(); len(now.Monitors) != 2 || len(now.Tabs) != 1 || len(now.Specs) != 0 {
		t.Fatalf("the first look finds %+v", now)
	}

	commit(t, r.Top, map[string]string{settings.Specs + "/café.md": "# Café\n"})
	// git compares the checkout with main once more after a change, and not again.
	put(t, r.Top, settings.Monitors+"/own.md", "mine\n")

	if now := look(); !slices.Equal(now.Lacking, []string{settings.Monitors + "/own.md"}) {
		t.Errorf("main lacks %q, want the new monitor", now.Lacking)
	}

	if err := r.book.Update(t.Context(), func(b *book.Book) error { b.Log(book.Event{What: book.Passed}); return nil }); err != nil {
		t.Fatal(err)
	}

	before := starts()
	now := look()
	look()

	if n := starts() - before; n != 0 {
		t.Errorf("two more looks started git and rex %d times, want none", n)
	}

	if err := os.Remove(filepath.Join(r.Top, settings.Monitors, "own.md")); err != nil {
		t.Fatal(err)
	}

	if now := look(); len(now.Lacking) != 0 {
		t.Errorf("main lacks %q, though the new monitor is gone", now.Lacking)
	}

	want, err := tryGit(t.Context(), r.Top, "log", "-1", "--format=%s", git.Main)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasSuffix(now.Tip, " "+want) || !slices.Equal(now.Specs, []string{"café"}) || len(now.Log) != 1 {
		t.Errorf("the next look finds main at %q with the specs %q, and %d events", now.Tip, now.Specs, len(now.Log))
	}
}

// TestNowWaitsForTheHours checks that what the board counts down to is no time at which the monitor would not look.
func TestNowWaitsForTheHours(t *testing.T) {
	t.Parallel()

	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, "echo '[]'")

	hour := time.Now().Hour()
	commit(t, r.Top, map[string]string{settings.Monitors + "/lint.md": fmt.Sprintf(
		"---\ncheck: true\nevery: 20h\nbetween: %d-%d\n---\nFix it.\n", (hour+2)%24, (hour+3)%24)})

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		*b.Watch("lint") = book.Watch{At: time.Now().Add(-21 * time.Hour), What: book.Healthy}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	now, err := r.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	at := slices.IndexFunc(now.Monitors, func(m MonitorNow) bool { return m.Name == "lint" })
	if at < 0 {
		t.Fatal("kiln does not know the monitor")
	}

	if next := now.Monitors[at].Next; !next.After(now.At) {
		t.Errorf("at %s, outside its hours, the monitor is to look at %s", now.At, next)
	}
}

// TestOnlyAJobThatStoppedWaits checks that a job does not wait for the developer while its work goes on by itself. Its
// session is idle for a moment between two turns, and has no tab before it starts.
func TestOnlyAJobThatStoppedWaits(t *testing.T) {
	t.Parallel()

	const long = time.Hour
	for _, c := range []struct {
		name          string
		state         string        // what its session says, or "" for no tab
		says, changed time.Duration // for how long it says so, and the job is as it is
		opens         bool
		want          string
	}{
		{"between two turns", rex.Done, justNow, long, false, ""},
		{"stopped", rex.Done, long, long, false, job.Stopped},
		{"failed", rex.Failed, long, long, false, job.Stopped},
		{"has yet to hear that there is more to do", rex.Done, long, justNow, false, ""},
		{"at work", rex.Working, long, long, false, ""},
		{"opens", "", 0, justNow, true, ""},
		{"never opened", "", 0, long, true, job.Stopped},
		{"opened just now", "", 0, justNow, false, ""},
		{"closed", "", 0, long, false, job.Stopped},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := repoWithJob(t)

			err := r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
					j.Block, j.State, j.Changed = "block:1", job.Working, time.Now().Add(-c.changed)
					if c.opens {
						j.Block = ""
					}
				})

				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			tabs := ""
			if c.state != "" {
				tabs = tabThat(`"state":"` + c.state + `",` + stamped(c.says))
			}

			playRex(t, r, `[ "$1" != all ] || printf %s '`+tabs+`'`)

			now, err := r.Now(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if got := now.Jobs[0].Needs(); got != c.want {
				t.Errorf("the job needs the developer for %q, want %q", got, c.want)
			}
		})
	}
}

// TestPressAnswersOnlyWhatWasAsked checks that a key reaches a session only while its status and its screen ask what
// the developer saw. The key would otherwise answer another question, or allow a command that nobody read.
func TestPressAnswersOnlyWhatWasAsked(t *testing.T) {
	t.Parallel()
	r, _ := repoWithJob(t)
	// The name stands there in each session that has one.
	asking := claudetest.Question("How many?", "One", "Two") + claudetest.Name("bugs-gone")

	const (
		claudes = `{"app":"` + claude.App + `",`
		same    = claudes + `"state":"blocked","kind":"question","msg":"Which size?"}`
	)

	saw := rex.Status{State: rex.Blocked, Kind: rex.Question, Says: "Which size?"}

	for _, c := range []struct {
		name, record string
		screen       string // where it is not what the developer saw
		sent         bool
	}{
		{"the same", same, "", true},
		{"another question", claudes + `"state":"blocked","kind":"question","msg":"Which color?"}`, "", false},
		{"a permission", claudes + `"state":"blocked","kind":"permission","msg":"Which size?"}`, "", false},
		{"nothing", claudes + `"state":"working","msg":"Which size?"}`, "", false},
		{"the same as time goes by", same, "⏺ Running · 41s\n" + asking, true},
		{"the same in a tab of another width", same, strings.ReplaceAll(asking, "How many", "How\n  many"), true},
		{"another part of the question", same, strings.ReplaceAll(asking, "How many", "How large"), false},
		{"a request that the screen does not show yet", same, "⏺ Running\n", false},
		{"another program", `{"app":"cargo","state":"blocked","kind":"question","msg":"Which size?"}`, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			screen := filepath.Join(t.TempDir(), "screen")
			if err := os.WriteFile(screen, []byte(cmp.Or(c.screen, "⏺ Running\n"+asking)), 0o600); err != nil {
				t.Fatal(err)
			}

			log := playRex(t, r, `case "$1" in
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

// TestReplyAnswersOnlyWhatWasRead checks that words from the board answer no question that came up after the board
// looked. Where the developer led on from what they saw, only the status tells.
func TestReplyAnswersOnlyWhatWasRead(t *testing.T) {
	t.Parallel()
	r, _ := repoWithJob(t)
	asked := rex.Status{State: rex.Blocked, Kind: rex.Question, Says: "Which size?"}

	works := rex.Status{State: rex.Working}
	size, color := claudetest.Question("Which size?", "One", "Two"), claudetest.Question("Which color?", "Red", "Blue")
	for _, c := range []struct {
		name   string
		asked  rex.Status
		saw    string
		screen string
		sent   bool
	}{
		{"what was read", asked, size, size, true},
		{"a question that came up", works, claudetest.Input(""), size, false},
		{"another question", rex.Status{State: rex.Blocked, Kind: rex.Question, Says: "Why?"}, "", size, false},
		{"another part", asked, size, color, false},
		{"the part that a key led to", asked, "", color, true},
		{"a question whose text was not there yet", asked, claudetest.Input(""), size, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := playRex(t, r, `case "$1" in
all) echo '`+tabThat(`"state":"blocked","kind":"question","msg":"Which size?"`)+`' ;;
screen) [ ! -e "$0.sent" ] && printf %s '`+c.screen+`' ;;
send) : >"$0.sent" ;;
esac`)
			err := r.Reply(t.Context(), "block:1", "three", c.asked, c.saw)

			ran, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}

			// The stand-in shows nothing after that, so Reply ends with an error in any case.
			if sent := strings.Contains(string(ran), "send -s block:1 "); sent != c.sent {
				t.Errorf("the words were sent: %t (%v), want %t", sent, err, c.sent)
			}
		})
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
