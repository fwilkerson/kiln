package kiln

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestABoardGetsTheirStatusLine checks that kiln keeps what the developer's own status line said last of a job, for the
// board. As in Claude Code, one that fails says nothing. It goes with the job, or a later one of that name would get it.
func TestABoardGetsTheirStatusLine(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)

	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, `case "$1" in new | run) echo '{"block_ids":["block:new"]}' ;; esac`)

	runs := filepath.Join(t.TempDir(), "runs") // until the test ends
	put(t, filepath.Dir(runs), "runs", "")

	for _, c := range []struct{ command, want string }{
		{"printf '\\033[31mred\\033[0m $1'", "\x1b[31mred\x1b[0m $1"}, {"echo half; exit 1", ""}, {"echo more", "more\n"}, {"", ""},
		{await.While(runs) + " & echo last", "last\n"}, // what it leaves holds up nothing
	} {
		own, err := json.Marshal(map[string]any{"statusLine": map[string]string{"type": "command", "command": c.command}})
		if err != nil {
			t.Fatal(err)
		}

		put(t, config, "settings.json", string(own))

		in := strings.NewReader(claudetest.Status(r.Tree(id), "s1", 1))
		if unnoted, _ := StatusLine(t.Context(), r.Top, id, in, new(bytes.Buffer)); unnoted != nil {
			t.Fatal(unnoted)
		}

		if got, err := r.StatusLine(id); err != nil || got != c.want {
			t.Errorf("of %q, the board gets %q (%v), want %q", c.command, got, err, c.want)
		}
	}

	// A session that the job's own only tries out may have kiln's status line too.
	change(t, r, id, func(j *job.Facts) { j.Session = "s1" })

	put(t, config, "settings.json", `{"statusLine": {"type": "command", "command": "echo trial"}}`)

	trial := strings.NewReader(claudetest.Status(r.Tree(id), "trial", 1))
	if unnoted, err := StatusLine(t.Context(), r.Top, id, trial, new(bytes.Buffer)); unnoted != nil || err != nil {
		t.Fatal(unnoted, err)
	}

	if got, err := r.StatusLine(id); err != nil || got != "last\n" {
		t.Errorf("after a trial, the board gets %q (%v), want that of the job's own session", got, err)
	}

	if err := r.end(t.Context(), id); err != nil {
		t.Fatal(err)
	}

	if err := r.book.KeepStatusLine(id, []byte("late")); err != nil { // by a session that was just closing
		t.Fatal(err)
	}

	if _, err := r.start(t.Context(), job.Task{ID: id, From: "bugs"}, false); err != nil {
		t.Fatal(err)
	}

	if got, err := r.StatusLine(id); err != nil || got != "" {
		t.Errorf("a later job of that name begins with %q (%v)", got, err)
	}
}

// TestTheLogTellsWhatWorkCost checks what the log holds of a job whose session had its work reviewed, landed it, and then
// did more. A review in the background goes on past the end of a turn. The coordinator's cost is no job's.
func TestTheLogTellsWhatWorkCost(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir()) // the developer's own status line may do anything

	r, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/look", "/check"}, Rounds: 5}, "")
	playRex(t, r, "exit 1")

	hears := func(events ...claudetest.Event) {
		for _, e := range events {
			if err := r.Hook(t.Context(), id, strings.NewReader(e.In("s1").String()), new(bytes.Buffer)); err != nil {
				t.Fatal(err)
			}
		}
	}
	costs := func(id, session string, totals ...float64) {
		for _, usd := range totals {
			in := strings.NewReader(claudetest.Status(r.Tree(id), session, usd))
			if unnoted, err := StatusLine(t.Context(), r.Top, id, in, new(bytes.Buffer)); unnoted != nil || err != nil {
				t.Fatal(unnoted, err)
			}
		}
	}

	change(t, r, id, func(j *job.Facts) { j.Starts = true })
	hears(claudetest.Starts(claudetest.New))
	costs(id, "s1", 0, 1)
	commit(t, r.Tree(id), fixed)
	hears(claudetest.Tries("look"))
	costs(id, "s1", 2, 4)
	hears(claudetest.RunsSkill("look"))
	costs(id, "s1", 5)
	hears(claudetest.Tries("check"), claudetest.LaunchesSkill("check", "a1"))
	costs(id, "s1", 6)
	hears(claudetest.Stops("It is checked."))
	costs(id, "s1", 8)
	hears(claudetest.BackgroundEnded("a1", claudetest.Completed))
	costs(id, "s1", 9, 10)
	hears(claudetest.Stops("It is back."))
	costs(id, "s1", 10.5) // which it told too late for the line on the landing

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		b.Coordinator.Opens("")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("c1"))
	costs("", "c1", 7)
	coordinatorHears(t, r, claudetest.Closes().In("c1"))

	// This time the session looks itself, as it does with a skill that does not ask for an agent.
	hears(claudetest.Prompted("Sort them too."))
	costs(id, "s1", 11)
	hears(claudetest.Tries("look"), claudetest.Uses("look"))
	costs(id, "s1", 11.5)
	hears(claudetest.Launches("a3"))
	costs(id, "s1", 12)

	// Its tab closes in the middle of a review, and the session goes on in another.
	hears(claudetest.Tries("check"), claudetest.LaunchesSkill("check", "a2"), claudetest.Starts(claudetest.Resumed))
	costs(id, "s1", 13, 14)

	err = r.book.Update(t.Context(), func(b *book.Book) error {
		if jobs, _ := jobsNow(b, nil, func() bool { return false }); jobs[0].USD != 14 {
			t.Errorf("the board gets $%v for the job, want $14", jobs[0].USD)
		}

		b.Remove(id)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	log, err := r.book.Log()
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, e := range log {
		if e.SpentUSD > 0 || e.JobTotalUSD > 0 {
			got = append(got, strings.TrimSpace(fmt.Sprint(e.What, " ", e.Job, e.Kind, " ", e.Session, " ", e.Effort, " ",
				e.SpentUSD, "/", e.JobTotalUSD, " ", e.Review)))
		}
	}

	of := id + "bug s1 high "

	want := []string{"spent " + of + "2/0", "spent " + of + "3/0 look #1", "spent " + of + "1/0",
		"spent " + of + "3/0 check #1", "spent " + of + "1/0", "landed " + of + "0/10",
		"spent coordinator c1 high 7/0", "spent " + of + "0.5/0", "working " + of + "0/10.5",
		"spent " + of + "1/0", "spent " + of + "0.5/0 look #2",
		"spent " + of + "2/0"}
	if !slices.Equal(got, want) {
		t.Errorf("the log tells\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if end := book.Ends(log)[0]; end.What != string(job.Landed) || end.JobTotalUSD != 14 {
		t.Errorf("the job %s for $%v, want it landed for $14", end.What, end.JobTotalUSD)
	}
}
