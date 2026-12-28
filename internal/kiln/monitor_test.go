package kiln

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestDue checks when a monitor that looks at night does so on a laptop that sleeps then.
func TestDue(t *testing.T) {
	night := settings.Monitor{Name: "bugs", Every: 20 * time.Hour, From: 1, To: 6, Lines: true, Sessions: 1}

	busy := []JobNow{{From: "bugs", State: job.Working}}
	at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		name string
		last book.Watch
		jobs []JobNow
		now  time.Time
		want bool
	}{
		{"the next night", book.Watch{At: at(10, 3)}, nil, at(11, 1), true},
		{"the day after", book.Watch{At: at(10, 3)}, nil, at(11, 10), false},
		{"a night asleep", book.Watch{At: at(10, 3)}, nil, at(12, 10), true},
		{"more work by day", book.Watch{At: at(10, 3), More: true}, nil, at(10, 10), false},
		{"more work at night", book.Watch{At: at(10, 3), More: true}, nil, at(10, 4), true},
		{"more work and no session free", book.Watch{At: at(10, 3), More: true}, busy, at(10, 4), false},
		{"the first day", book.Watch{Met: at(10, 9)}, nil, at(10, 10), false},
		{"the first night", book.Watch{Met: at(10, 9)}, nil, at(11, 1), true},
		{"the first night asleep", book.Watch{Met: at(10, 9)}, nil, at(11, 10), true},
	} {
		if got := isDue(night, c.now, c.last, c.jobs); got != c.want {
			t.Errorf("%s: due is %t, want %t", c.name, got, c.want)
		}
	}
}

// TestFoundKeepsItsText checks that the book gives back what a check found, or kiln would take it for new at each look.
func TestFoundKeepsItsText(t *testing.T) {
	items := foundIn(settings.Monitor{Lines: true}, "caf\xe9.go\n")

	text, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}

	var kept []string
	if err := json.Unmarshal(text, &kept); err != nil || !slices.Equal(kept, items) {
		t.Errorf("the book holds %q (%v), and the check found %q", kept, err, items)
	}

	// The second sequence has no end.
	items = foundIn(settings.Monitor{Lines: true}, "\x1b[31ma.md\x1b[0m\nb.md\x1b]0;title\nc.md\n")
	if !slices.Equal(items, []string{"a.md", "b.md ]0;title", "c.md"}) {
		t.Errorf("with escape sequences, the check found %q, want three files", items)
	}
}

// TestLookReadsStandardOutput checks that what a check says beside its output is no work. The check does not learn
// either which job kiln itself runs in.
func TestLookReadsStandardOutput(t *testing.T) {
	t.Setenv("KILN_JOB", "bugs-gone")

	m := settings.Monitor{Name: "bugs", Check: `echo "warning: slow" >&2; echo "a.md$KILN_JOB"`, Lines: true}
	if items, err := runCheck(t.Context(), m, t.TempDir(), ""); err != nil || !slices.Equal(items, []string{"a.md"}) {
		t.Errorf("the check finds %q (%v), want a.md alone", items, err)
	}
}
