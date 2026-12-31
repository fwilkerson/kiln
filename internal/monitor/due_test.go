package monitor

import (
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestNext checks when a monitor looks, such as one that looks at night on a laptop that sleeps then.
func TestNext(t *testing.T) {
	night := settings.Monitor{Name: "bugs", Every: 20 * time.Hour, From: 1, To: 6, Lines: true, Sessions: 1}
	late, always := night, night
	late.From, late.To = 22, 4
	always.From, always.To = 0, 0

	busy := []Job{{Item: "a.md", Works: true}}

	at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 5, 0, 0, time.Local) }
	opens := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		name      string
		m         settings.Monitor
		last      book.Watch
		jobs      []Job
		now, want time.Time
	}{
		{"the next night", night, book.Watch{At: at(10, 3)}, nil, at(11, 1), at(11, 1)},
		{"the evening before", night, book.Watch{At: at(10, 1)}, nil, at(10, 21), opens(11, 1)},
		{"the day after", night, book.Watch{At: at(10, 3)}, nil, at(11, 10), at(11, 23)},
		{"a night asleep", night, book.Watch{At: at(10, 3)}, nil, at(12, 10), at(12, 10)},
		{"more work by day", night, book.Watch{At: at(10, 3), More: true}, nil, at(10, 10), opens(11, 1)},
		{"more work at night", night, book.Watch{At: at(10, 3), More: true}, nil, at(10, 4), at(10, 4)},
		{"more work and no session free", night, book.Watch{At: at(10, 3), More: true}, busy, at(10, 4), opens(11, 1)},
		{"the first day", night, book.Watch{Met: at(10, 9)}, nil, at(10, 10), opens(11, 1)},
		{"the first night", night, book.Watch{Met: at(10, 9)}, nil, at(11, 1), at(11, 1)},
		{"the first night asleep", night, book.Watch{Met: at(10, 9)}, nil, at(11, 10), at(11, 10)},
		{"one that kiln has yet to meet", night, book.Watch{}, nil, at(10, 10), opens(11, 1)},
		{"hours past midnight", late, book.Watch{At: at(10, 1)}, nil, at(10, 12), opens(10, 22)},
		{"any hour", always, book.Watch{At: at(10, 3)}, nil, at(10, 12), at(10, 23)},
	} {
		if got := Next(c.m, c.now, c.last, c.jobs); !got.Equal(c.want) {
			t.Errorf("%s: it looks at %s, want %s", c.name, got, c.want)
		}

		if got, want := Due(c.m, c.now, c.last, c.jobs), c.want.Equal(c.now); got != want {
			t.Errorf("%s: due is %t, want %t", c.name, got, want)
		}
	}
}
