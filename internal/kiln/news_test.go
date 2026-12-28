package kiln

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
)

// TestEventsTellWhatIsNew checks that a watch begins with what holds and what ended lately, and then tells of each
// thing once. A question that comes back after its answer is news again, and one where only the choice moved is none.
func TestEventsTellWhatIsNew(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration, what State, job, note string) Event {
		return Event{At: now.Add(-d), What: string(what), Job: job, From: "lint", Note: note}
	}

	job := func(id string, s State, note string) JobNow { return JobNow{ID: id, State: s, Note: note} }
	log := []Event{ago(3*time.Hour, Started, "old", ""), ago(2*time.Hour, Landed, "old", ""),
		ago(time.Hour, Working, "old", ""), ago(time.Hour, Broken, "", "no go"), ago(time.Hour, Started, "a", ""), ago(time.Hour, Started, "b", ""),
		ago(4*time.Minute, Started, "new", ""), ago(3*time.Minute, Landed, "new", ""),
		ago(2*time.Minute, Dropped, "new", ""), ago(time.Minute, Dropped, "old", "")}
	part := claudetest.Question("How many?", "One", "Two", "Type something else")
	part2 := strings.Replace(part, "How many", "How large", 1)
	typed := strings.Replace(claudetest.Choose(part, 3), "Type something else", "five", 1)

	for _, all := range []bool{false, true} {
		n := newNews(now.Add(-10*time.Minute), all)

		log := slices.Clone(log)
		for _, look := range []struct {
			adds       []Event
			jobs       []JobNow
			want, more string // more is what comes only with all
		}{
			{nil, []JobNow{job("a", Working, ""), job("b", Working, "")}, "landed new, dropped old, working a, working b",
				""},
			{[]Event{ago(0, Landed, "a", ""), ago(0, Refused, "b", "")}, []JobNow{job("a", Landed, ""), job("b", Asks, part)},
				"landed a, asks b", "refused b"},
			{[]Event{ago(0, Dropped, "a", "")}, []JobNow{job("b", Asks, part)}, "", ""}, // which only closed its tab
			{nil, []JobNow{job("b", Asks, typed)}, "", ""},
			{nil, []JobNow{job("b", Asks, part2)}, "asks b", ""},
			{nil, []JobNow{job("b", Working, "")}, "", ""},
			{nil, []JobNow{job("b", Asks, part2)}, "asks b", ""},
			{[]Event{ago(0, Broken, "", "no go")}, nil, "", ""}, // as it was before the watch began
			{[]Event{ago(0, Broken, "", "no tool, at 10:41")}, nil, "broken lint", ""},
			{[]Event{ago(0, Broken, "", "no tool, at 10:42")}, nil, "", ""},
			{[]Event{ago(0, Healthy, "", "")}, nil, "", "healthy lint"},
			{[]Event{ago(0, Broken, "", "no tool, at 10:44")}, nil, "broken lint", ""},
		} {
			log = append(log, look.adds...)

			var got []string

			for _, e := range n.take(look.jobs, log, func(j JobNow) (Event, bool) {
				return Event{What: j.Needs(), Job: j.ID, Note: j.Note}, j.Waits()
			}) {
				about := e.Job
				if about == "" {
					about = e.From
				}

				got = append(got, e.What+" "+about)
			}

			slices.Sort(got)

			var want []string
			for _, some := range []string{look.want, look.more} {
				if some != "" && (all || some == look.want) {
					want = append(want, strings.Split(some, ", ")...)
				}
			}

			slices.Sort(want)

			if !slices.Equal(got, want) {
				t.Errorf("with all: %t, after %v the watch tells %q, want %q", all, look.adds, got, want)
			}
		}
	}
}

// TestNeedsAreCertain checks what a waiting agent hears of a session. That is the part of the question that its tab
// shows, and nothing while the tab does not show it yet.
func TestNeedsAreCertain(t *testing.T) {
	asks := `"state":"blocked","kind":"question","msg":"` + claudetest.Asks("First?") + `",`
	answers := claudetest.Answers("One", "Two")
	for _, c := range []struct {
		name, rex string
		waited    bool // whether the tab showed no part at a look before, long enough ago
		want      string
	}{
		{"a part of a question", "all) echo '" + tabThat(asks+stamped(0)) + "' ;; screen) cat <<'EOF'\n" +
			claudetest.Question("How many?", "One", "Two") + claudetest.Name("bugs-gone") + "EOF\n;;", false,
			"asks How many? " + strings.Join(strings.Fields(answers), " ")},
		{"one that the tab does not show yet", "all) echo '" + tabThat(asks+stamped(0)) + "' ;;", false, ""},
		{"one that the tab shows no more", "all) echo '" + tabThat(asks+stamped(time.Hour)) + "' ;;", false, ""},
		{"one that the tab never shows", "all) echo '" + tabThat(asks+stamped(time.Hour)) + "' ;;", true, "asks First?"},
		{"a permission", "all) echo '" + tabThat(`"state":"blocked","kind":"permission","msg":"approve Bash: ls"`) + "' ;;",
			false, "permission approve Bash: ls"},
		{"a session that stopped", "all) echo '" + tabThat(`"state":"idle",`+stamped(steady)) + "' ;;", false,
			"stopped its session stopped"},
		{"one at work", "all) echo '" + tabThat(`"state":"working"`) + "' ;;", false, "it needs nothing"},
		{"a Rex that does not answer", "all) exit 1 ;;", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, id := repoWithJob(t)

			err := r.update(t.Context(), func(b *book) error { b.Jobs[id].Block = "block:1"; return nil })
			if err != nil {
				t.Fatal(err)
			}

			rextest.Fake(t, "case \"$1\" in\n"+c.rex+"\nesac")

			eye := r.eye()

			jobs, _, err := eye.look(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if c.waited {
				eye.needs(t.Context(), jobs[0])
				last := eye.shown[id]
				last.since = last.since.Add(-steady)
				eye.shown[id] = last
			}

			got := ""

			switch e, certain := eye.needs(t.Context(), jobs[0]); {
			case certain:
				got = e.What + " " + strings.Join(strings.Fields(e.Note), " ")
			case e.What == "" && e.Job != "":
				got = "it needs nothing"
			}

			if got != c.want {
				t.Errorf("an agent hears %q, want %q", got, c.want)
			}
		})
	}
}

// TestSayReturnsOnceTheJobGoesOn checks that whoever waits for a job right after they answered it does not get the old
// question. The session's hook takes a moment to say that it goes on.
func TestSayReturnsOnceTheJobGoesOn(t *testing.T) {
	for _, was := range []State{Asks, Working} { // one whose session stopped is at work for the book
		t.Run(string(was), func(t *testing.T) {
			r, id := repoWithJob(t)

			err := r.update(t.Context(), func(b *book) error {
				b.Jobs[id].Block, b.Jobs[id].State = "block:1", was
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			log := rextest.Fake(t, `case "$1" in
all) echo '`+tabThat(`"state":"idle"`)+`' ;;
screen) printf '`+claudetest.Input("%s")+`' "$(cat "$0.typed" 2>/dev/null)" ;;
send) echo euros > "$0.typed" ;;
esac`)
			heard := make(chan error, 1)

			go func() {
				for ran := ""; !strings.Contains(ran, "send-key") && t.Context().Err() == nil; {
					time.Sleep(10 * time.Millisecond)

					text, _ := os.ReadFile(log) // rex may not have run yet
					ran = string(text)
				}

				time.Sleep(100 * time.Millisecond)

				heard <- r.update(t.Context(), func(b *book) error {
					b.applySessionEvent(b.Jobs[id], claude.Event{Kind: claude.Told, Words: []string{"euros"}}, nil, "")
					return nil
				})
			}()

			err = r.Say(t.Context(), id, "euros")
			if jobs, _, look := r.eye().look(t.Context()); errors.Join(err, look) != nil || jobs[0].Waits() {
				t.Errorf("once Say returned, the job is %+v (%v), want it at work", jobs, errors.Join(err, look))
			}

			if err := <-heard; err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestWaitGoesByWhatItWaitedFor checks that work which is dropped does not pass for landed, where the job had landed
// something before its session got more to do.
func TestWaitGoesByWhatItWaitedFor(t *testing.T) {
	r, id := repoWithJob(t)
	rextest.Fake(t, "exit 1")

	err := r.update(t.Context(), func(b *book) error {
		b.events = append(b.events, Event{At: time.Now().Add(-time.Hour), What: string(Landed), Job: id})
		b.Jobs[id].Block = "block:1"
		b.to(b.Jobs[id], Working, "", "")

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	dropped := make(chan error, 1)
	looks := make(chan bool, 1)
	r.Waits = func(string) { looks <- true } // once it cannot see into Rex

	go func() {
		<-looks

		dropped <- r.update(t.Context(), func(b *book) error {
			delete(b.Jobs, id)
			b.log(Event{What: Dropped, Job: id})

			return nil
		})
	}()

	if e, err := r.Wait(t.Context(), id, func(Event) error { return nil }); err != nil || e.What != Dropped {
		t.Errorf("the wait ends with %q (%v), want %s", e.What, err, Dropped)
	}

	if err := <-dropped; err != nil {
		t.Fatal(err)
	}
}

// stamped is the part of a status that tells how long ago the program said it.
func stamped(ago time.Duration) string {
	return `"updated_at":"` + time.Now().Add(-ago).Format(time.RFC3339Nano) + `"`
}

// tabThat is what Rex answers of the one tab block:1, where Claude Code says a status.
func tabThat(status string) string {
	return `[{"block":"block:1","records":[{"app":"` + claude.App + `",` + status + `}]}]`
}
