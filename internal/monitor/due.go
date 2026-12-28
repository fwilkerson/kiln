package monitor

import (
	"slices"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Job is a job that has a monitor's name, as far as it counts for what the monitor does next.
type Job struct {
	// Item is what the check found that the job is for.
	Item string
	// Spec is whether it builds a spec that has the monitor's name, and so takes none of its sessions.
	Spec bool
	// Works is whether its session is at work. One that waits for the developer keeps its item, and holds up no other.
	Works bool
}

// Due is whether a monitor may look at a time, after its last look. More work has it look early, once a session is free
// for it.
func Due(m settings.Monitor, now time.Time, last book.Watch, jobs []Job) bool {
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

	return last.More && free(m, jobs) > 0 || !now.Before(since)
}

// Pick chooses the items that get a session now, and passes over those in skip and those that a job is for. more is
// true where it leaves some for later.
func Pick(m settings.Monitor, items, skip []string, jobs []Job) (next []string, more bool) {
	left := free(m, jobs)

	for _, item := range items {
		switch {
		case slices.Contains(skip, item), slices.ContainsFunc(jobs, func(j Job) bool { return j.Item == item }):
		case left > 0:
			next = append(next, item)
			left--
		default:
			more = true
		}
	}

	return next, more
}

// free is how many more sessions of a monitor may start.
func free(m settings.Monitor, jobs []Job) int {
	left := m.Sessions

	for _, j := range jobs {
		switch {
		case j.Spec:
		case !m.Lines:
			return 0
		case j.Works:
			left--
		}
	}

	return left
}
