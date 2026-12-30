// Package await has a test wait for what another process does, and has that process wait for the test. Only tests
// use it.
//
// Nothing here has a limit of its own, since that would tell how busy the machine is, and not whether the code works.
package await

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// Context is the context of a test, and ends shortly before go test reaches its own limit. A test that hangs then still
// says why it failed, and ends what it started.
func Context(t *testing.T) context.Context {
	t.Helper()

	end, limited := t.Deadline()
	if !limited {
		return t.Context()
	}

	ctx, cancel := context.WithDeadline(t.Context(), end.Add(-10*time.Second))
	t.Cleanup(cancel)

	return ctx
}

// Until waits until ok returns true. Where the [Context] of the test ends first, the test fails, and names what it
// waited for.
func Until(t *testing.T, what string, ok func() bool) {
	t.Helper()

	for ctx := Context(t); !ok(); time.Sleep(10 * time.Millisecond) {
		if ctx.Err() != nil {
			t.Fatalf("there is still no sign of %s", what)
		}
	}
}

// While is a command for sh that runs for as long as a file is there. It also ends with the program of the test, which
// deletes no file where it is killed.
func While(file string) string {
	return fmt.Sprintf("while [ -e '%s' ] && kill -0 %d 2>/dev/null; do sleep 0.01; done", file, os.Getpid())
}
