package coprocess

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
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

	p := program("while read -r name; do [ $name = b ] || sleep 0.3; echo \"$name 1\"; echo $name; done")

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	if _, _, err := p.Ask(ctx, "a"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the request that is cut off fails with %v", err)
	}

	if _, body, err := p.Ask(t.Context(), "b"); string(body) != "b" || err != nil {
		t.Errorf("the next one gets %q (%v), want b", body, err)
	}
}

func program(script string) *Program {
	return New(func() *exec.Cmd { return exec.Command("sh", "-c", script) })
}
