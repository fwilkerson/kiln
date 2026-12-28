package kiln

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestRevive checks that kiln goes on with a session only once Rex says that its tab is gone, or has only a shell in it
// since Rex restarted, and in a worktree. A second session would work against the first, and one without a worktree
// would change the developer's checkout.
func TestRevive(t *testing.T) {
	for _, c := range []struct {
		name, all string
		opens     bool
	}{
		{"no answer", "exit 1", false},
		{"a tab that is open", `echo '[{"block":"block:1"}]'`, false},
		{"a closed tab", "echo '[]'", true},
		{"a tab that Rex brought back", `echo '[{"block":"block:1","restored":true}]'`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
			change(t, r, id, func(j *job.Facts) { j.Block, j.Session = "block:1", "mine" })

			if err := os.Remove(filepath.Join(r.Tree(id), ".git")); err != nil {
				t.Fatal(err)
			}

			log := rextest.Fake(t, `case "$1" in all) `+c.all+` ;; run|new) echo '{"block_ids":["block:2"]}' ;; esac`)

			if err := r.revive(t.Context()); (err != nil) != (c.all == "exit 1") {
				t.Errorf("revive returns %v", err)
			}

			j, err := r.Job(id)
			if err != nil {
				t.Fatal(err)
			}

			if opened := j.Block == "block:2"; opened != c.opens {
				t.Errorf("a tab was opened: %t, want %t", opened, c.opens)
			}

			if c.opens && !r.worktree(id).Exists() {
				t.Error("the session has no worktree")
			}

			ran, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			if goesOn := strings.Contains(string(ran), "KILN_PROMPT="+cutOff); goesOn != c.opens {
				t.Errorf("the session hears that it was cut off: %t, want %t. Rex ran:\n%s", goesOn, c.opens, ran)
			}

			if closed := strings.Contains(string(ran), "block close -s block:1 block:1"); closed != c.opens {
				t.Errorf("the old tab was closed: %t, want %t. Rex ran:\n%s", closed, c.opens, ran)
			}
		})
	}
}

// TestSayAfterARestart checks that words for a job go to its session, and not to the shell that Rex left in its tab.
// The developer may say them from that very shell, and kiln would end with it.
func TestSayAfterARestart(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:1")
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	change(t, r, id, func(j *job.Facts) { j.Block, j.Session = "block:1", "mine" })

	log := rextest.Fake(t, `case "$1" in
all) echo '[{"block":"block:1","restored":true}]' ;;
run|new) echo '{"block_ids":["block:2"]}' ;;
esac`)

	if err := r.Say(t.Context(), id, "Round half up."); err != nil {
		t.Fatal(err)
	}

	ran, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(ran), "KILN_PROMPT=Round half up.") {
		t.Errorf("no session starts with the words (%v). Rex ran:\n%s", err, ran)
	}

	if strings.Contains(string(ran), "block close") {
		t.Errorf("kiln closes the tab that it runs in. Rex ran:\n%s", ran)
	}
}
