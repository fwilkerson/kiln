package proc

import (
	"testing"
	"time"

	"github.com/fwilkerson/practices/repotest"
)

// TestFactsDarwin holds each number the package doc states of macOS alone to the constant it comes from.
func TestFactsDarwin(t *testing.T) {
	repotest.Facts(t, map[string]bool{"lsof, with a timeout of 5 s": lsofLimit == 5*time.Second})
}
