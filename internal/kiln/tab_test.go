package kiln

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestRevive checks that kiln goes on with a session only once Rex says that its tab is gone, and in a worktree. A
// second session would work against the first, and one without a worktree would change the developer's checkout.
func TestRevive(t *testing.T) {
	for _, c := range []struct {
		name, inspect string
		opens         bool
	}{{"no answer", "exit 1", false}, {"a tab that is open", "echo '{}'", false}, {"a closed tab", "exit 3", true}} {
		t.Run(c.name, func(t *testing.T) {
			r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")

			err := r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block = "block:1" })
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := os.Remove(filepath.Join(r.Tree(id), ".git")); err != nil {
				t.Fatal(err)
			}

			rextest.Fake(t, `case "$1" in session) `+c.inspect+` ;; run|new) echo '{"block_ids":["block:2"]}' ;; esac`)

			if err := r.revive(t.Context()); (err != nil) != (c.inspect == "exit 1") {
				t.Errorf("revive returns %v", err)
			}

			b, err := r.book.Read()
			if err != nil {
				t.Fatal(err)
			}

			if opened := jobIn(t, b, id).Facts().Block == "block:2"; opened != c.opens {
				t.Errorf("a tab was opened: %t, want %t", opened, c.opens)
			}

			if c.opens && !r.worktree(id).Exists() {
				t.Error("the session has no worktree")
			}
		})
	}
}
