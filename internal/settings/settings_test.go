package settings

import (
	"reflect"
	"strings"
	"testing"
)

// TestGateAlone checks that a project need only name its gate: kiln still starts a session, and sends its work back to
// it where the gate fails.
func TestGateAlone(t *testing.T) {
	if c, err := parseConfig(`{"gate": ["true"]}`); err != nil || c.Rounds < 1 || c.Session == "" {
		t.Errorf("with a gate alone, kiln goes by %+v (%v), want rounds, and a command that starts a session", c, err)
	}
}

// TestReviewsAreToldApart checks that kiln takes no review that it could not tell from another, or from none. One run
// would else count for two of them.
func TestReviewsAreToldApart(t *testing.T) {
	for _, review := range []string{`["/look low", "/look high"]`, `[""]`} {
		if c, err := parseConfig(`{"gate": ["true"], "review": ` + review + `}`); err == nil ||
			!strings.Contains(err.Error(), "review") {
			t.Errorf("with the reviews %s, kiln goes by %+v (%v), want an error that names them", review, c, err)
		}
	}
}

// TestTheMachineWins checks that whoever has few tokens to spare can set what a coordinator runs on, over what the
// project says and for their machine alone. What neither sets stays as kiln has it.
func TestTheMachineWins(t *testing.T) {
	t.Setenv("KILN_COORDINATOR_MODEL", "sonnet")

	c, err := parseConfig(`{"gate": ["true"], "coordinator": {"model": "haiku", "effort": "high"}}`)
	want := Coordinator{Model: "sonnet", Effort: "high", AgentEffort: "medium"}
	if got := c.Coordinator.WithEnv(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("a coordinator runs on %+v (%v), want %+v", got, err, want)
	}
}
