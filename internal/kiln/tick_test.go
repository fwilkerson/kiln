package kiln

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestOffDuringTick checks that a monitor does not look once the developer turned it off, though the check of another
// ran at the time.
func TestOffDuringTick(t *testing.T) {
	t.Parallel()
	r, id := repoWithJob(t)
	config(t, r, settings.Config{Gate: []string{"true"}})

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		b.Remove(id)
		b.On["first"], b.On["second"] = true, true

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	wait, changed := during(t, func() error { return r.Off(t.Context(), "second") })
	for name, check := range map[string]string{"first": wait, "second": "true"} {
		file := filepath.Join(r.Top, settings.Monitors, name+".md")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(file, []byte("---\ncheck: "+check+"\n---\nFix it.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustGit(t, r.Top, "add", "--all", settings.Monitors)
	mustGit(t, r.Top, "commit", "--quiet", "-m", "chore: add monitors")

	if err := r.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := <-changed; err != nil {
		t.Fatal(err)
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if b.Watch("first").At.IsZero() {
		t.Error("the monitor that is on did not look")
	}

	if at := b.Watch("second").At; !at.IsZero() {
		t.Errorf("the monitor looked at %s, after it was turned off", at)
	}
}

// TestTheLogSaysWhatKindOfJob checks that a line on a job says what kind it is, by which the board finds it once it is
// long over. A monitor of any name may have found a bug, and one with no check gives its own name to its job.
func TestTheLogSaysWhatKindOfJob(t *testing.T) {
	t.Parallel()

	found := func(monitor, item string) job.Task {
		return taskFor(settings.Monitor{Name: monitor}, item, func(string) bool { return false })
	}

	for want, task := range map[string]job.Task{
		"spec": {ID: "cart", From: "cart", Spec: true, Source: settings.Specs + "/cart.md"},
		"bug":  found("reports", "bugs/lost-page.md"),
		"":     found("hunt", ""),
	} {
		s := book.New(t.TempDir(), nil)
		if err := s.Update(t.Context(), func(b *book.Book) error { b.Add(job.New(task, nil)); return nil }); err != nil {
			t.Fatal(err)
		}

		if log, err := s.Log(); err != nil || len(log) != 1 || log[0].Kind != want {
			t.Errorf("the log says of %s: %+v (%v), want one line on a %q", task.ID, log, err, want)
		}
	}
}
