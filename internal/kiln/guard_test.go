package kiln

import "testing"

// TestSensitiveInAnyCase checks that no file gets past the developer by the case of its name. A Mac's disk takes
// .Claude/ for .claude/, and a session there cannot even commit such a name beside the other.
func TestSensitiveInAnyCase(t *testing.T) {
	t.Parallel()

	if !under(".Claude/settings.json", ".claude") || !under("billing/tax.go", "Billing/") {
		t.Error("a name in another case is not sensitive")
	}
}
