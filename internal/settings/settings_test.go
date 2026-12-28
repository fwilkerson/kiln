package settings

import "testing"

// TestGateAlone checks that a project need only name its gate: kiln still starts a session, and sends its work back to
// it where the gate fails.
func TestGateAlone(t *testing.T) {
	if c, err := parseConfig(`{"gate": ["true"]}`); err != nil || c.Rounds < 1 || c.Session == "" {
		t.Errorf("with a gate alone, kiln goes by %+v (%v), want rounds, and a command that starts a session", c, err)
	}
}

// TestTheMachineWins checks that whoever has few tokens to spare can set what a coordinator runs on, over what the
// project says and for their machine alone. What neither sets stays as kiln has it.
func TestTheMachineWins(t *testing.T) {
	t.Setenv("KILN_COORDINATOR_MODEL", "sonnet")

	c, err := parseConfig(`{"gate": ["true"], "coordinator": {"model": "haiku", "effort": "high"}}`)
	if got, want := c.Coordinator.WithEnv(), (Coordinator{"sonnet", "high", "medium"}); err != nil || got != want {
		t.Errorf("a coordinator runs on %+v (%v), want %+v", got, err, want)
	}
}
