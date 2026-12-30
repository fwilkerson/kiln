package coprocess

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/await"
)

// TestAProgramThatEndedStartsAgain checks that a request still gets its answer where the program ended after the last
// one, as rex does once its server restarts.
func TestAProgramThatEndedStartsAgain(t *testing.T) {
	t.Parallel()

	p := program("read -r name; echo \"$name 3\"; echo one")
	for range 3 {
		if head, body, err := p.Ask(t.Context(), "a"); head != "a" || string(body) != "one" || err != nil {
			t.Fatalf("the answer is %q, %q (%v)", head, body, err)
		}
	}
}

// TestAProgramThatFailsSaysWhy checks that the developer reads what the program printed as it failed.
func TestAProgramThatFailsSaysWhy(t *testing.T) {
	t.Parallel()

	_, _, err := program("echo no server >&2; exit 1").Ask(t.Context(), "a")
	if err == nil || !strings.Contains(err.Error(), "no server") {
		t.Errorf("the error is %v", err)
	}
}

// TestAProgramThatIsNotThereIsAnError checks that each request fails where the program cannot start, as on a machine
// without rex.
func TestAProgramThatIsNotThereIsAnError(t *testing.T) {
	t.Parallel()

	p := New(func() *exec.Cmd { return exec.Command("there-is-no-such-program") })
	for range 2 {
		if _, _, err := p.Ask(t.Context(), "a"); !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("the error is %v", err)
		}
	}
}

// TestARequestThatIsCutOffLeavesNoAnswer checks that the next request does not get the answer to one that was cut off.
func TestARequestThatIsCutOffLeavesNoAnswer(t *testing.T) {
	t.Parallel()

	asked := filepath.Join(t.TempDir(), "a") // for as long as the program works on that request
	p := program("while read -r name; do [ $name = b ] || { : >'" + asked + "'; " +
		"while [ -e '" + asked + "' ]; do sleep 0.01; done; }; echo \"$name 1\"; echo $name; done")

	ctx, cancel := context.WithCancel(t.Context())
	failed := make(chan error, 1)

	go func() {
		_, _, err := p.Ask(ctx, "a")
		failed <- err
	}()

	await.Until(t, "the request", func() bool { _, err := os.Stat(asked); return err == nil })
	cancel()

	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("the request that is cut off fails with %v", err)
	}

	if err := os.Remove(asked); err != nil {
		t.Fatal(err)
	}

	if _, body, err := p.Ask(t.Context(), "b"); string(body) != "b" || err != nil {
		t.Errorf("the next one gets %q (%v), want b", body, err)
	}
}

func program(script string) *Program {
	return New(func() *exec.Cmd { return exec.Command("sh", "-c", script) })
}
