package await

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestTheLimitGoesByTheMachine checks that a wait for what never comes ends after about a minute, and that a machine too
// busy to start a program soon gets longer.
func TestTheLimitGoesByTheMachine(t *testing.T) {
	t.Parallel()

	for start, want := range map[time.Duration]time.Duration{
		5 * time.Millisecond:   time.Minute,
		300 * time.Millisecond: 5 * time.Minute,
	} {
		synctest.Test(t, func(t *testing.T) {
			began := time.Now()

			waitLongEnough(t.Context(), func() { time.Sleep(start) })

			if took := time.Since(began); took != want {
				t.Errorf("where a start takes %s, a wait gives up after %s, want %s", start, took, want)
			}
		})
	}
}
