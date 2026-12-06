package kiln

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// window is a span of whole hours of the day in which a run of a monitor may start. The package doc's Windows gives
// its rules. from is the hour it opens at, and to the hour it closes at.
type window struct {
	from, to int
}

// windowForm matches a window as monitor.json writes it, such as 22-6.
var windowForm = regexp.MustCompile(`^(\d{1,2})-(\d{1,2})$`)

// parseWindow reads text, a window as monitor.json writes it. It answers false for another form or an hour above
// 23. It also answers false when the from and to hours are equal.
func parseWindow(text string) (window, bool) {
	m := windowForm.FindStringSubmatch(text)
	if m == nil {
		return window{}, false
	}

	from, _ := strconv.Atoi(m[1])
	to, _ := strconv.Atoi(m[2])
	return window{from: from, to: to}, from <= 23 && to <= 23 && from != to
}

// holds is whether w is open in the hour of the day hour.
func (w window) holds(hour int) bool {
	if w.from < w.to {
		return w.from <= hour && hour < w.to
	}

	return hour >= w.from || hour < w.to
}

// windowRefusals say why kiln may not run a monitor whose monitor.json names windows. It refuses an empty list, and
// each window that parseWindow cannot read, whose refusal quotes it.
func windowRefusals(windows []string) refusals {
	if windows != nil && len(windows) == 0 {
		return refusals{{"names no window in its monitor.json's windows, so it could never run",
			`name a window, such as "22-6", or drop windows`}}
	}

	var refused refusals
	for _, w := range windows {
		if _, ok := parseWindow(w); !ok {
			refused = append(refused, refusal{fmt.Sprintf("names the window %q in its monitor.json, which is no "+
				"span of hours", w), `write each window as <from>-<to>, two different whole hours from 0 to 23, ` +
				`such as "22-6"`})
		}
	}

	return refused
}

// open is whether a run of m may start at t. It may when m names no window, or when t falls inside one.
func (m monitor) open(t time.Time) bool {
	if m.Windows == nil {
		return true
	}

	hour := t.Local().Hour()
	for _, text := range m.Windows {
		if w, ok := parseWindow(text); ok && w.holds(hour) {
			return true
		}
	}

	return false
}

// opening is the first start of an hour after t at which one of m's windows is open. It answers t when none opens
// within two days, which only a monitor kiln refuses could name.
func (m monitor) opening(t time.Time) time.Time {
	local := t.Local()
	hour := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, time.Local)
	for range 48 {
		hour = hour.Add(time.Hour)
		if m.open(hour) {
			return hour
		}
	}

	return t
}

// starts says when a look starts m next, by m's history h, at the time now. The package doc's Windows gives the rule.
// It answers start true when a look at now starts m. Otherwise, the first look after at starts m.
func (h *history) starts(m monitor, now time.Time) (at time.Time, start bool) {
	due := h.due(m, now)
	if due && m.open(now) {
		return now, true
	}

	at = now
	if !due {
		at = h.next(m)
	}

	if !m.open(at) {
		at = m.opening(at)
	}

	return at, false
}
