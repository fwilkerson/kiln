package monitor

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/fwilkerson/kiln/internal/settings"
)

// TestCheckNamesFilesAsTheyAre checks that a check which has git list files finds each by its name, also one that git
// quotes for others. The job would else be for a file that is not there.
func TestCheckNamesFilesAsTheyAre(t *testing.T) {
	t.Parallel()

	m := settings.Monitor{Name: "bugs", Lines: true,
		Check: "git init --quiet . && touch größe.md && git add größe.md && git ls-files"}
	if items, err := Check(t.Context(), m, t.TempDir(), ""); err != nil || !slices.Equal(items, []string{"größe.md"}) {
		t.Errorf("the check finds %q (%v), want größe.md", items, err)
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
	if items, err := Check(t.Context(), m, t.TempDir(), ""); err != nil || !slices.Equal(items, []string{"a.md"}) {
		t.Errorf("the check finds %q (%v), want a.md alone", items, err)
	}
}
