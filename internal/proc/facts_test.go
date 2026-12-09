package proc

import (
	"testing"
	"time"

	"github.com/fwilkerson/practices/repotest"
)

// TestFacts holds each number the package doc states to the constant it comes from.
func TestFacts(t *testing.T) {
	repotest.Facts(t, map[string]bool{"its children have 10 s to close its output": outputGrace == 10*time.Second,
		"the tree polls the table every 50 ms": treePoll == 50*time.Millisecond,
	})
}
