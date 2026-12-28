package git

import "testing"

// TestValidateName checks that a name is refused where git would take it for no branch.
func TestValidateName(t *testing.T) {
	for name, ok := range map[string]bool{
		"café": true, "go-1.27": true, "my monitor": false, "a..b": false, "a:b": false, "deps.lock": false,
	} {
		if err := ValidateName(name); (err == nil) != ok {
			t.Errorf("the name %q gives %v, want it taken: %t", name, err, ok)
		}
	}
}
