package board

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/kiln"
)

// TestFindReachesAllThatIsPast checks what the board lists while the developer looks for something, by name and by
// kind, and that esc brings the rest back. What waits on them is there throughout.
func TestFindReachesAllThatIsPast(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.h = 100 // so that the whole list shows
	now := kiln.Now{Specs: []string{"gift-cards"}, Jobs: []kiln.JobNow{
		{Job: kiln.Job{ID: "refunds", From: "refunds", Spec: true, State: kiln.Asks}},
		{Job: kiln.Job{ID: "deps-go-x", From: "deps-go", State: kiln.Working}, Open: true}}}
	over := func(job, from, kind string) {
		now.Log = append(now.Log, kiln.Event{At: time.Unix(int64(len(now.Log)), 0), What: string(kiln.Landed), Job: job,
			From: from, Kind: kind})
	}

	over("slow-Gate", "slow-Gate", "spec")
	over("lost-page", "reports", "bug")
	for i := range recent {
		over(fmt.Sprint("hunt-", i), "hunt", "")
	}

	next, _ := d.took(looked{now: now})
	d.model = next.(model)
	const older = "2 older: / finds them"
	all := len(d.rows)
	if text := ansi.Strip(d.draw()); all != 3+recent || !strings.Contains(text, older) {
		t.Fatalf("the board lists %d rows, want %d and %q:\n%s", all, 3+recent, older, text)
	}

	for what, want := range map[string][]string{
		"gate":    {"refunds", "slow-Gate"},
		"spec":    {"refunds", "gift-cards", "slow-Gate"},
		"bug":     {"refunds", "lost-page"},
		"deps-go": {"refunds", "deps-go-x"},
		"nothing": {"refunds"},
	} {
		d.press("/")
		for _, letter := range what {
			d.press(string(letter))
		}

		d.press("enter")
		var got []string
		for _, r := range d.rows {
			got = append(got, r.name())
		}

		text := ansi.Strip(d.draw())
		if !slices.Equal(got, want) || !strings.Contains(text, "/ "+what) || strings.Contains(text, "older") {
			t.Errorf("/%s lists %q, want %q, and the board shows:\n%s", what, got, want, text)
		}

		if r, _ := d.selected(); r.name() != want[min(1, len(want)-1)] && what != "spec" {
			t.Errorf("/%s selects %s, want the first row that has it", what, r.name())
		}

		if d.press("esc"); len(d.rows) != all {
			t.Errorf("after /%s, esc leaves %d rows, want %d", what, len(d.rows), all)
		}
	}
}

// TestWordsReachARowThatNoLongerMatches checks that a session gets the words that the developer is writing to it. Its
// tab may take another name meanwhile, which does not have what they looked for.
func TestWordsReachARowThatNoLongerMatches(t *testing.T) {
	t.Parallel()
	d := newDesk(t, atWork("alpha"))
	for _, key := range []string{"/", "l", "enter", "m", "x"} {
		d.press(key)
	}

	named := atWork("alpha")
	named.Name = "beta"
	d.look(named)
	if d.press("enter"); !slices.Equal(*d.calls, []string{"say alpha x"}) {
		t.Errorf("the board asks for %q, want that alpha hears x", *d.calls)
	}
}
