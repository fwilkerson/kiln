package settings

import "testing"

// TestGateAlone checks that a project need only name its gate: kiln still starts a session, and sends its work back to
// it where the gate fails.
func TestGateAlone(t *testing.T) {
	if c, err := parseConfig(`{"gate": ["true"]}`); err != nil || c.Rounds < 1 || c.Session == "" {
		t.Errorf("with a gate alone, kiln goes by %+v (%v), want rounds, and a command that starts a session", c, err)
	}
}
