package kiln

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/fwilkerson/practices/repotest"
)

// TestFacts holds each number the package doc states to the constant it comes from.
func TestFacts(t *testing.T) {
	repotest.Facts(t, map[string]bool{
		"pauses it for 5 minutes":              unknownReset == 5*time.Minute,
		"last 16 KiB of each command's output": outputKept == 16<<10,
		"its interval, less 30 minutes, ago":   slack == 30*time.Minute,
		"up to 3 tries":                        auditTries == 3,
		"of at most 72":                        titleMax == 72,
		"tries the lock again each 200 ms":     commandsRetry == 200*time.Millisecond,
		"kiln waits 30 s for it":               notifyWait == 30*time.Second,
		"or 24 when unset":                     defaultHours == 24,
		"a whole number from 0 to 65535":       ^settings{}.Hours == 65535,
		"It is 1 hour when unset":              defaultTimeout == time.Hour,
		"The notify program gets 30 s":         notifyWait == 30*time.Second,
		`and "rounds": 3`:                      sharedRounds(t) == 3,
		"kiln asks again each second":          onlineEvery == time.Second,
		"or 15 s have passed":                  onlineFor == 15*time.Second,
		"holds a block of 10 ports":            blockSize == 10,
		"port is 20000 plus a multiple of 10":  portsFrom == 20000 && blockSize == 10,
		"below 30000":                          portsTo == 30000,
		"try each 1 s":                         daemonRetry == time.Second,
		"the clock is read each minute":        daemonTick == time.Minute,
		"or runs past 30 s":                    loginWait == 30*time.Second,
	})
}

// sharedRounds is the rounds that kiln init adds to a preset's kiln.json that lacks them.
func sharedRounds(t *testing.T) int {
	var shared struct{ Rounds int }
	if err := json.Unmarshal([]byte(sharedDefaults), &shared); err != nil {
		t.Fatal(err)
	}

	return shared.Rounds
}
