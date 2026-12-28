package kiln

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
)

const (
	// checkTime bounds one run of a check, and gateTime one run of the gate.
	checkTime = time.Hour
	gateTime  = time.Hour
)

// foundIn splits what the check of a monitor printed into pieces of work. It leaves out colors, and makes the rest
// valid UTF-8, which the book can give back as it is.
func foundIn(m settings.Monitor, out string) []string {
	out = strings.TrimSpace(plain.Text(strings.ToValidUTF8(out, string(utf8.RuneError))))
	if out == "" {
		return nil
	}

	if !m.Lines {
		return []string{out}
	}

	var items []string
	for line := range strings.Lines(out) {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(items, line) {
			items = append(items, line)
		}
	}

	return items
}

// freeSessions is how many more sessions of a monitor may start beside those in jobs.
func freeSessions(m settings.Monitor, jobs []JobNow) int {
	free := m.Sessions
	for _, j := range jobs {
		if j.From != m.Name || j.Spec {
			continue
		}

		if !m.Lines {
			return 0
		}

		// A job that waits for the developer keeps its item, and holds up no other.
		if j.State == job.Working && !j.Waits() {
			free--
		}
	}

	return free
}

// isDue is whether a monitor may look at a time, after its last look. More work has it look early, once a session is
// free for it.
func isDue(m settings.Monitor, now time.Time, last book.Watch, jobs []JobNow) bool {
	since := last.At.Add(m.Every)
	if last.At.IsZero() {
		since = last.Met
	}

	if m.From != m.To {
		hour := now.Hour()
		if m.From < m.To && (hour < m.From || hour >= m.To) || m.From > m.To && hour < m.From && hour >= m.To {
			return now.Sub(since) >= 24*time.Hour
		}
	}

	return last.More && freeSessions(m, jobs) > 0 || !now.Before(since)
}

// runCheck runs the check of a monitor in dir, and returns the pieces of work that it found.
func runCheck(ctx context.Context, m settings.Monitor, dir, since string) ([]string, error) {
	if m.Check == "" {
		return []string{""}, nil
	}

	ctx, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()

	var out, failed bytes.Buffer

	env := append(git.PlainPaths(os.Environ()), "KILN_SINCE="+since) // a line may be a path, as git ls-files prints it
	if err := shell.Run(ctx, dir, m.Check, &out, &failed, env...); err != nil {
		return nil, fmt.Errorf("the check failed: %w\n%s", err, plain.Tail(out.String()+failed.String(), 20))
	}

	return foundIn(m, out.String()), nil
}
