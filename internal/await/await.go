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

// Context is the context of a test, and ends once there is no more hope for what the test waits for. That is after
// about a minute, and later on a very busy machine. It always ends shortly before go test reaches its own limit, so a
// test that hangs still says why it failed, and ends what it started.
func Context(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := whileThereIsHope(t)
	t.Cleanup(cancel)

	return ctx
}

// Until waits until ok returns true. The test fails where that takes longer than a [Context] lasts, and names what it
// waited for.
func Until(t *testing.T, what string, ok func() bool) {
	t.Helper()

	ctx, cancel := whileThereIsHope(t)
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

// A wait goes on for a minute at least, and until the machine has started a small program 100 times, one after another.
// What tests wait for is mostly such starts, so a machine too busy to do that soon gets as much more time.
const (
	atLeast = time.Minute
	starts  = 100
)

// loseHope returns once start ran often enough, or ctx ended. It leaves the machine alone for most of the time.
func loseHope(ctx context.Context, start func()) {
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

func whileThereIsHope(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())

	if end, limited := t.Deadline(); limited {
		stop := time.AfterFunc(time.Until(end)-10*time.Second, cancel)
		context.AfterFunc(ctx, func() { stop.Stop() })
	}

	go func() {
		defer cancel()

		loseHope(ctx, func() { _ = exec.CommandContext(ctx, "/bin/sh", "-c", ":").Run() })
	}()

	return ctx, cancel
}
