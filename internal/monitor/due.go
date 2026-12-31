package monitor

import (
	"cmp"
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
	// Works is whether its session is at work. One that waits for the developer keeps its item, but leaves its place to
	// another session where the monitor has Lines.
	Works bool
}

// Due is whether it is time for a monitor to look for work again, by [Next].
func Due(m settings.Monitor, now time.Time, last book.Watch, jobs []Job) bool {
	return !Next(m, now, last, jobs).After(now)
}

// Next is the first time from now on at which a monitor may look for work again: its Every has passed since the last
// look, and it is within its hours. If the last look left work for later, that need not wait for Every once a session
// is free. A look that is a day overdue may start outside the hours.
func Next(m settings.Monitor, now time.Time, last book.Watch, jobs []Job) time.Time {
	since := last.At.Add(m.Every)
	if last.At.IsZero() {
		since = cmp.Or(last.Met, now)
	}

	since = since.In(now.Location()) // the hours are those of where the laptop is now
	overdue := since.Add(24 * time.Hour)

	next := now
	if since.After(now) && (!last.More || free(m, jobs) <= 0) {
		next = since
	}

	for !inHours(m, next) && next.Before(overdue) {
		next = nextHour(next)
		if next.After(overdue) {
			next = overdue
		}
	}

	return next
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

// free is how many more sessions of a monitor may start. Without Lines, it is none while the monitor has any job of its
// own, even one that waits for the developer.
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

// inHours is whether a time is within the hours of a monitor, as any time is for one without hours.
func inHours(m settings.Monitor, at time.Time) bool {
	hour := at.Hour()

	switch {
	case m.From < m.To:
		return m.From <= hour && hour < m.To
	case m.From > m.To:
		return m.From <= hour || hour < m.To
	}

	return true
}

// nextHour is when the clock shows the next full hour. It adds to the time, since [time.Date] may go back where the
// clock skips an hour in spring.
func nextHour(at time.Time) time.Time {
	past := time.Duration(at.Minute())*time.Minute + time.Duration(at.Second())*time.Second +
		time.Duration(at.Nanosecond())

	return at.Add(time.Hour - past)
}
