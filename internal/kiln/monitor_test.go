package kiln

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

// TestDue checks when a monitor that looks at night does so on a laptop that sleeps then.
func TestDue(t *testing.T) {
	night := Monitor{Name: "bugs", Every: 20 * time.Hour, From: 1, To: 6, Lines: true, Sessions: 1}
	busy := map[string]*Job{"bugs-one": {From: "bugs", State: Working}}
	at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		name string
		last Watch
		jobs map[string]*Job
		now  time.Time
		want bool
	}{
		{"the next night", Watch{At: at(10, 3)}, nil, at(11, 1), true},
		{"the day after", Watch{At: at(10, 3)}, nil, at(11, 10), false},
		{"a night asleep", Watch{At: at(10, 3)}, nil, at(12, 10), true},
		{"more work by day", Watch{At: at(10, 3), More: true}, nil, at(10, 10), false},
		{"more work at night", Watch{At: at(10, 3), More: true}, nil, at(10, 4), true},
		{"more work and no session free", Watch{At: at(10, 3), More: true}, busy, at(10, 4), false},
		{"the first day", Watch{Met: at(10, 9)}, nil, at(10, 10), false},
		{"the first night", Watch{Met: at(10, 9)}, nil, at(11, 1), true},
		{"the first night asleep", Watch{Met: at(10, 9)}, nil, at(11, 10), true},
	} {
		if got := night.due(c.now, c.last, c.jobs); got != c.want {
			t.Errorf("%s: due is %t, want %t", c.name, got, c.want)
		}
	}
}

// TestEachLine checks what a monitor's keys each and sessions make of a check that prints two lines.
func TestEachLine(t *testing.T) {
	for _, c := range []struct {
		name, keys string
		jobs       []string
		atOnce     int
	}{
		{"neither key", "", []string{"a.md\nb.md"}, 1},
		{"each line", "each: line\n", []string{"a.md", "b.md"}, 1},
		{"two at once", "each: line\nsessions: 2\n", []string{"a.md", "b.md"}, 2},
		{"two at once, the other way around", "sessions: 2\neach: line\n", []string{"a.md", "b.md"}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, err := parseMonitor("bugs", "---\ncheck: ls\n"+c.keys+"---\nFix {{found}}.\n")
			if err != nil {
				t.Fatal(err)
			}

			if jobs := m.found("a.md\nb.md\n"); !slices.Equal(jobs, c.jobs) || m.Sessions != c.atOnce {
				t.Errorf("the jobs are %q, %d at once. Want %q, %d at once", jobs, m.Sessions, c.jobs, c.atOnce)
			}
		})
	}
}

// TestEachLineRefuses checks that kiln names the mistake in keys that would do nothing.
func TestEachLineRefuses(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"each: file", `each: "file": it can only be line`},
		{"sessions: 2", "sessions: 2 needs each: line. Without it, one session gets all that the check prints"},
	} {
		_, err := parseMonitor("bugs", "---\n"+c.keys+"\n---\nFix {{found}}.\n")
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", c.keys, err, c.want)
		}
	}
}

// TestFoundKeepsItsText checks that the book gives back what a check found, or kiln would take it for new at each look.
func TestFoundKeepsItsText(t *testing.T) {
	items := Monitor{Lines: true}.found("caf\xe9.go\n")
	text, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}

	var kept []string
	if err := json.Unmarshal(text, &kept); err != nil || !slices.Equal(kept, items) {
		t.Errorf("the book holds %q (%v), and the check found %q", kept, err, items)
	}
}

// TestLookReadsStandardOutput checks that what a check says beside its output is no work. The check does not learn
// either which job kiln itself runs in.
func TestLookReadsStandardOutput(t *testing.T) {
	t.Setenv("KILN_JOB", "bugs-gone")
	m := Monitor{Name: "bugs", Check: `echo "warning: slow" >&2; echo "a.md$KILN_JOB"`, Lines: true}
	if items, err := m.look(t.Context(), t.TempDir(), ""); err != nil || !slices.Equal(items, []string{"a.md"}) {
		t.Errorf("the check finds %q (%v), want a.md alone", items, err)
	}
}
