package kiln

import (
	"bytes"
	"testing"
)

// TestScript checks that a gate or a check runs as it is written, and fails with any command of a pipe. Where the next
// command only cut one off, the error says so, and what to write instead.
func TestScript(t *testing.T) {
	t.Parallel()

	const cut = "exit status 141: a command in a pipe was cut off, since the next one had read enough. " +
		"If that is no failure, have the next one read all, as sed -n 1p does for head -1, and grep for grep -q"
	for _, c := range []struct{ command, prints, fails string }{
		{"((echo a); echo b)", "a\nb\n", ""},
		{"echo 'echo a | (exit 3) | cat' >part; . ./part", "", "exit status 3"},
		{"no-such-tool 2>/dev/null | cat", "", "exit status 127"},
		{"yes a | head -1", "a\n", cut},
		{"echo 'yes a | head -1' >part; . ./part", "a\n", cut},
		{"seq 1 200000 | sed -n 1p", "1\n", ""},
	} {
		t.Run(c.command, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer

			fails := ""
			if err := script(t.Context(), t.TempDir(), c.command, &out, &out); err != nil {
				fails = err.Error()
			}

			if out.String() != c.prints || fails != c.fails {
				t.Errorf("it prints %q and fails with %q, want %q and %q", out.String(), fails, c.prints, c.fails)
			}
		})
	}
}
