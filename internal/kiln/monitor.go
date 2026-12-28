package kiln

import (
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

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
