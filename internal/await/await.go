// Package await has a test wait for what another process does. Only tests use it.
package await

import (
	"testing"
	"time"
)

// Until waits until ok returns true. It has no limit of its own, since that would tell how busy the machine is, and not
// whether the code works. Shortly before go test reaches its own limit, the test fails, and names what it waited for.
func Until(t *testing.T, what string, ok func() bool) {
	t.Helper()

	for end, limited := t.Deadline(); !ok(); time.Sleep(10 * time.Millisecond) {
		if limited && time.Until(end) < toFail {
			t.Fatalf("there is still no sign of %s", what)
		}
	}
}

// toFail is what a test needs to say why it failed, and to end what it started.
const toFail = 10 * time.Second
