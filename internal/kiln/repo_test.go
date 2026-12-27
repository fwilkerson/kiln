package kiln

import (
	"bytes"
	"testing"
)

// TestScriptFailsInsideAPipe checks that a gate or a check fails with any command of a pipe. It goes on where the next
// command had read enough, and so cut one off.
func TestScriptFailsInsideAPipe(t *testing.T) {
	t.Parallel()
	const forever = "while :; do echo a; done" // the shell itself is cut off here, and no program
	const trap = "{ trap 'echo b >&2' EXIT; yes a; }"
	for _, c := range []struct {
		command, prints string
		fails           bool
	}{
		{"no-such-tool | sort", "", true},
		{"no-such-tool | yes | head -1", "", true},
		{"(exit 3) | sort | cat", "", true},
		{"echo a | (exit 3) | sort", "", true},
		{"{ set -e; false; echo a; } | cat", "", true},
		{"found=$(no-such-tool | sort) || exit 1", "", true},
		{"cat <<end | (exit 3) | sort\na\nend", "", true},
		{"echo 'a", "", true},
		{"(exit 3); { s=$?; echo a; exit $s; } | cat", "", true},
		{"! echo a | grep -q a", "", true},
		{"(exit 3) | sort || true; echo b", "b\n", false},
		{"! (exit 3) | sort", "", false},
		{"! echo a | grep -q b", "", false},
		{"! echo a | cat | grep -q b", "", false},
		{"time echo a | cat", "a\n", false},
		{"set -e; if (exit 3); then :; else echo $? | cat; fi", "3\n", false},
		{trap + " | head -1", "a\n", false},
		{"yes a | head -1", "a\n", false},
		{"yes a | cat | head -1", "a\n", false},
		{forever + " | head -1", "a\n", false},
		{"{ yes a | cat; } | head -1", "a\n", false},
		{"yes a | grep -q a && echo b", "b\n", false},
		{"if yes a | grep -q a; then echo b; fi", "b\n", false},
		{"set -e; a=$(yes a | head -1); echo \"$a`yes b | head -1`\"", "ab\n", false},
	} {
		t.Run(c.command, func(t *testing.T) {
			t.Parallel()
			var out, failed bytes.Buffer
			err := script(t.Context(), t.TempDir(), c.command, &out, &failed)
			if (err != nil) != c.fails {
				t.Errorf("it gives %v, want an error: %t\n%s", err, c.fails, failed.String())
			}

			if !c.fails && out.String() != c.prints {
				t.Errorf("it prints %q, want %q", out.String(), c.prints)
			}
		})
	}
}
