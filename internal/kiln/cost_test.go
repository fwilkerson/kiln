package kiln

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestTheLogTellsWhatWorkCost checks what the log holds of a job whose session had its work reviewed, landed it, and then
// did more. A review in the background goes on past the end of a turn. The coordinator's cost is no job's.
func TestTheLogTellsWhatWorkCost(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir()) // the developer's own status line may do anything

	rextest.Fake(t, "exit 1")

	r, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/look", "/check"}, Rounds: 5}, "")
	hears := func(events ...claudetest.Event) {
		for _, e := range events {
			if err := r.Hook(t.Context(), id, strings.NewReader(e.In("s1").String()), new(bytes.Buffer)); err != nil {
				t.Fatal(err)
			}
		}
	}
	costs := func(id, session string, totals ...float64) {
		for _, usd := range totals {
			in := strings.NewReader(claudetest.Status(session, usd))
			if uncounted, err := StatusLine(t.Context(), r.Top, id, in, new(bytes.Buffer)); uncounted != nil || err != nil {
				t.Fatal(uncounted, err)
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
