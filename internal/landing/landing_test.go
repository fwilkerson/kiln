package landing

import (
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestOneKilnTellsTheSession checks that no other kiln tells a session why its work was refused while one is about to,
// where the first was killed before it did.
func TestOneKilnTellsTheSession(t *testing.T) {
	t.Parallel()
	w, id := shop(t, settings.Config{Gate: []string{"true"}}, "")

	err := w.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.Unsaid, j.Changed = &job.Unsaid{Tell: "Mend it."}, time.Now().Add(-2*tells)
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if left, err := w.CutOff(); err != nil || len(left) != 1 {
		t.Errorf("after the kill, %d jobs are cut off (%v), want one", len(left), err)
	}

	if tell, err := w.Land(t.Context(), id); err != nil || tell != "Mend it." {
		t.Errorf("the next kiln is to say %q (%v), want what the first did not", tell, err)
	}

	left, err := w.CutOff()
	if err != nil {
		t.Fatal(err)
	}

	if tell, err := w.Land(t.Context(), id); err != nil || tell != "" || len(left) != 0 {
		t.Errorf("a third is to say %q too (%v), and %d jobs are cut off", tell, err, len(left))
	}
}
