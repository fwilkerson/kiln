package delta

import "testing"

// TestOnlyDeltaIsRun checks that kiln runs a pager only where that is delta, however git's settings name it. Another
// one would get arguments that it does not know, or wait for a key.
func TestOnlyDeltaIsRun(t *testing.T) {
	for _, c := range []struct {
		core, diff string
		want       bool
	}{
		{"delta", "", true},
		{"/opt/homebrew/bin/delta --dark", "", true},
		{"LESS=FRX delta", "", true},
		{"less", "delta", true},
		{"delta", "true", true},
		{"delta", "false", false},
		{"delta", "less", false},
		{"less -R", "", false},
		{"", "", false},
	} {
		if got := New(map[string]string{"core.pager": c.core, "pager.diff": c.diff}, "."); (got != nil) != c.want {
			t.Errorf("with the pagers %q and %q, kiln runs delta: %t, want %t", c.core, c.diff, got != nil, c.want)
		}
	}
}
