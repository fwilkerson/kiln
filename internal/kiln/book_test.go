package kiln

import (
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestTheLogSaysWhatKindOfJob checks that a line on a job says what kind it is, by which the board finds it once it is
// long over. A monitor of any name may have found a bug, and one with no check gives its own name to its job.
func TestTheLogSaysWhatKindOfJob(t *testing.T) {
	t.Parallel()

	found := func(monitor, item string) job.Task {
		return taskFor(settings.Monitor{Name: monitor}, item, func(string) bool { return false })
	}

	for want, task := range map[string]job.Task{
		"spec": {ID: "cart", From: "cart", Spec: true, Source: specs + "/cart.md"},
		"bug":  found("reports", "bugs/lost-page.md"),
		"":     found("hunt", ""),
	} {
		var b book
		if b.take(job.New(task, nil)); b.events[0].Kind != want {
			t.Errorf("the log says that %s is a %q, want %q", task.ID, b.events[0].Kind, want)
		}
	}
}
