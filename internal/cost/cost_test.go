package cost

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"
)

// TestEachDollarCountsOnce checks what an account makes of the totals that its sessions tell, one after the other. It
// goes through the disk before each of them, as each comes from another process.
func TestEachDollarCountsOnce(t *testing.T) {
	t.Parallel()

	a := new(Account)
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)

	for _, c := range []struct {
		name    string
		happens func()
		session string
		total   float64
		want    float64 // of the account
	}{
		{"a session that never began, as of a trial", nil, "trial", 9, 0},
		{"one that just started", func() { a.Began("s1", true) }, "s1", 0, 0},
		{"it spends", nil, "s1", 2, 2},
		{"it says so again", nil, "s1", 2, 2},
		{"it goes on in a new tab, after its exit cost some", func() { a.Began("s1", false) }, "s1", 2.5, 2.5},
		{"it lost count, since it was killed", func() { a.Began("s1", false) }, "s1", 1, 2.5},
		{"it goes on from there", nil, "s1", 1.5, 3},
		{"what it told before comes late", nil, "s1", 1.2, 3},
		{"and it says again where it stands", nil, "s1", 1.5, 3},
		{"/clear begins another", func() { a.Began("s2", true) }, "s2", 1, 4},
		{"/resume goes back to the first", func() { a.Began("s1", false) }, "s1", 1.5, 4},
		{"/resume goes to one of the developer's own", func() { a.Began("s3", false) }, "s3", 50, 4},
		{"that one spends", nil, "s3", 51, 5},
	} {
		if c.happens != nil {
			c.happens()
		}

		text, err := json.Marshal(a)
		if err == nil {
			a = new(Account)
			err = json.Unmarshal(text, a)
		}

		if err != nil {
			t.Fatal(err)
		}

		a.Told(at, Run{Session: c.session}, c.total)

		if a.USD() != c.want {
			t.Fatalf("%s: the account holds $%v, want $%v", c.name, a.USD(), c.want)
		}
	}

	var logged float64

	a.ClosePart()

	for _, part := range a.TakeClosed() {
		logged += part.USD
	}

	if again := a.TakeClosed(); logged != a.USD() || len(again) > 0 {
		t.Errorf("the log gets $%v and then %+v, want all $%v once", logged, again, a.USD())
	}
}

// TestPartsTellWhatItWentTo checks that the log can tell each review from the rest, one effort from the next, and to
// about ten minutes when it was. A session tells its cost only after it spent it.
func TestPartsTellWhatItWentTo(t *testing.T) {
	t.Parallel()

	a := new(Account)
	a.Began("s1", true)

	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	tells := func(effort string, total float64) {
		at = at.Add(time.Minute)
		a.Told(at, Run{Session: "s1", Effort: effort}, total)
	}

	tells("low", 1)
	a.ReviewBegan("look")
	tells("low", 2) // the call that started the review
	tells("low", 5)
	a.ReviewEnded("")
	tells("low", 6) // the last of the review
	tells("low", 7)
	a.ReviewBegan("check")
	a.ReviewWentOn("a1")
	tells("low", 8)
	a.ReviewEnded("") // the session goes on beside it
	tells("low", 9)
	a.ReviewEnded("a1")
	tells("low", 10)
	a.ReviewBegan("look")
	tells("low", 11)
	tells("low", 13)
	a.ReviewsLost() // its tab closed
	tells("low", 14)
	tells("high", 15)

	at = at.Add(longest)

	tells("high", 15)
	tells("high", 16) // which stays open

	var got []string
	for _, part := range a.TakeClosed() {
		got = append(got, fmt.Sprintf("%s %s $%v", part.Effort, part.Review, part.USD))
	}

	want := []string{"low  $2", "low look #1 $4", "low  $2", "low check #1 $2", "low  $1", "low look #2 $2", "low  $1",
		"high  $1"}
	if !slices.Equal(got, want) {
		t.Errorf("the log gets\n%q, want\n%q", got, want)
	}
}
