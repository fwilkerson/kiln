package kiln

import "testing"

// TestTheLogSaysWhatKindOfJob checks that a line on a job says what kind it is, by which the board finds it once it is
// long over. A monitor of any name may have found a bug, and one with no check gives its own name to its job.
func TestTheLogSaysWhatKindOfJob(t *testing.T) {
	t.Parallel()

	for want, j := range map[string]Job{
		"spec": {ID: "cart", From: "cart", Spec: true},
		"bug":  {ID: "reports-lost-page", From: "reports", Item: "bugs/lost-page.md"},
		"":     {ID: "hunt", From: "hunt"},
	} {
		var b book
		if b.to(&j, Landed, "", ""); b.events[0].Kind != want {
			t.Errorf("the log says that %s is a %q, want %q", j.ID, b.events[0].Kind, want)
		}
	}
}
