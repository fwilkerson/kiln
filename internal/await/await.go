// Package await has a test wait for what another process does, and has that process wait for the test. Only tests
// use it.
//
// A wait has no limit in seconds alone, since that would tell how busy the machine is, and not whether the code works.
package await

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Context is the context of a test, and ends once there is no more hope for what the test waits for. That is about a
// minute after the call, and later on a very busy machine. At the latest, it ends shortly before go test reaches its
// own limit, so a test that hangs still says why it failed, and ends what it started.
func Context(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := withLimit(t)
	t.Cleanup(cancel)

	return ctx
}

// Until waits until ok returns true. The test fails where that takes longer than a [Context] lasts, and names what it
// waited for.
func Until(t *testing.T, what string, ok func() bool) {
	t.Helper()

	ctx, cancel := withLimit(t)
	defer cancel()

	for ; !ok(); time.Sleep(10 * time.Millisecond) {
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

// A wait goes on for a minute at least, and until the machine has started a small program 100 times. With the pauses
// between them, that takes over a minute where a start takes over 60 ms. What tests wait for is mostly such starts, so
// a busy machine gets more time.
const (
	atLeast = time.Minute
	starts  = 100
)

// waitLongEnough returns after a minute, or once start has run 100 times where that takes longer, or when ctx ends. It
// pauses after each run for nine times as long as the run took, which leaves the machine to the tests.
func waitLongEnough(ctx context.Context, start func()) {
	least := time.After(atLeast)

	for range starts {
		began := time.Now()

		start()

		select {
		case <-ctx.Done():
			return
		case <-time.After(9 * time.Since(began)):
		}
	}

	select {
	case <-ctx.Done():
	case <-least:
	}
}

// withLimit is the context of a test with the limit that [Context] describes. Cancel it once the wait is over, since it
// starts small programs until then.
func withLimit(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())

	if end, limited := t.Deadline(); limited {
		stop := time.AfterFunc(time.Until(end)-10*time.Second, cancel)
		context.AfterFunc(ctx, func() { stop.Stop() })
	}

	go func() {
		defer cancel()

		waitLongEnough(ctx, func() { _ = exec.CommandContext(ctx, "/bin/sh", "-c", ":").Run() })
	}()

	return ctx, cancel
}
