package settings

import (
	"testing"
	"time"
)

// TestEachLine checks what a monitor's keys each and sessions set, in whichever order they stand.
func TestEachLine(t *testing.T) {
	for _, c := range []struct {
		name, keys string
		lines      bool
		atOnce     int
	}{
		{"neither key", "", false, 1},
		{"each line", "each: line\n", true, 1},
		{"two at once", "each: line\nsessions: 2\n", true, 2},
		{"two at once, the other way around", "sessions: 2\neach: line\n", true, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, err := parseMonitor("bugs", "---\ncheck: ls\n"+c.keys+"---\nFix {{found}}.\n")
			if err != nil || m.Lines != c.lines || m.Sessions != c.atOnce {
				t.Errorf("each line is work of its own: %t, %d at once (%v). Want %t, %d at once", m.Lines, m.Sessions, err,
					c.lines, c.atOnce)
			}
		})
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
