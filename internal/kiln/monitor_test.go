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

	// The second sequence has no end.
	items = Monitor{Lines: true}.found("\x1b[31ma.md\x1b[0m\nb.md\x1b]0;title\nc.md\n")
	if !slices.Equal(items, []string{"a.md", "b.md ]0;title", "c.md"}) {
		t.Errorf("with escape sequences, the check found %q, want three files", items)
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

// TestMonitorName checks that a name is refused where git would take it for no branch.
func TestMonitorName(t *testing.T) {
	for name, ok := range map[string]bool{
		"café": true, "go-1.27": true, "my monitor": false, "a..b": false, "a:b": false, "deps.lock": false,
	} {
		if err := named(name); (err == nil) != ok {
			t.Errorf("the name %q gives %v, want it taken: %t", name, err, ok)
		}
	}
}

// TestMonitorRefuses checks that kiln names the mistake in settings that would not do what they seem to.
func TestMonitorRefuses(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"each: file", `each: "file": it can only be line`},
		{"sessions: 2", "sessions: 2 needs each: line. Without it, one session gets all that the check prints"},
		{"every: 0", `every: "0": it must be more than 0`},
		{"every: -1h", `every: "-1h": it must be more than 0`},
		{"between: 1-6pm", `between: "1-6pm": it must be two hours from 0 to 24, such as 1-6`},
		{"check:", `check: "": it has no value, so leave out the key`},
	} {
		_, err := parseMonitor("bugs", "---\n"+c.keys+"\n---\nFix {{found}}.\n")
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", c.keys, err, c.want)
		}
	}
}

// TestMonitorWithoutSettings checks that a prompt alone is a monitor, and that settings are not taken for a prompt.
func TestMonitorWithoutSettings(t *testing.T) {
	for _, text := range []string{"Tidy up.\n", "---\n---\nTidy up.\n", "\n---\r\n# None.\r\n---\r\nTidy up.\r\n"} {
		if m, err := parseMonitor("tidy", text); err != nil || m.Prompt != "Tidy up." || m.Every != 24*time.Hour {
			t.Errorf("%q gives %+v (%v), want the prompt alone, once a day", text, m, err)
		}
	}

	for _, text := range []string{
		"check: ls\n---\nTidy up.\n", "every: 1 day\n---\nTidy up.\n", "# Nightly.\ncheck: ls\n---\nTidy up.\n",
		"---\ncheck: ls\nTidy up.\n", "# Nightly.\n---\ncheck: ls\n---\nTidy up.\n",
		"# Nightly.\n\ncheck: ls\n---\nTidy up.\n",
	} {
		if m, err := parseMonitor("tidy", text); err == nil {
			t.Errorf("%q gives %+v, want an error", text, m)
		}
	}
}
