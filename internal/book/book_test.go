package book

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
)

// TestATurnWaitsForTheLanding checks that no kiln judges a turn of a job while another is at its landing. Both would
// take the same work to main, and send the session what is missing twice.
func TestATurnWaitsForTheLanding(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir(), nil)

	unlock, err := s.TryLock(t.Context(), Landing("cart"))
	if err != nil || unlock == nil {
		t.Fatalf("the landing has no lock (%v)", err)
	}

	defer unlock()

	if unlock, err := s.TryLock(t.Context(), EndingTurn("cart")); err != nil || unlock != nil {
		t.Errorf("the turn is judged beside the landing: %t (%v)", unlock != nil, err)
	}
}

// TestNoChangeWithoutItsLines checks that the book does not change where the log cannot take the lines of the change.
// Nothing would ever tell of it otherwise, such as to whoever waits for the job.
func TestNoChangeWithoutItsLines(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "log.jsonl"), 0o755); err != nil { // which takes no lines
		t.Fatal(err)
	}

	s := New(dir, nil)
	err := s.Update(t.Context(), func(b *Book) error {
		b.Add(job.New(job.Task{ID: "cart"}, nil))
		return nil
	})

	if b, unread := s.Read(); err == nil || unread != nil || len(b.Jobs()) != 0 {
		t.Errorf("the change ends with %v, and the book holds %v (%v)", err, b, unread)
	}
}
