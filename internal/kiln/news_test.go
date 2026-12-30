package kiln

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
)

// TestEventsTellWhatIsNew checks that a watch begins with what holds and what ended lately, and then tells of each
// thing once. A question that comes back after its answer is news again, and one where only the choice moved is none.
func TestEventsTellWhatIsNew(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration, what job.State, id, note string) book.Event {
		return book.Event{At: now.Add(-d), What: string(what), Job: id, From: "lint", Note: note}
	}

	again := func(e book.Event) book.Event { e.Again = true; return e }
	jobNow := func(id string, s job.State, note string) JobNow { return JobNow{ID: id, State: s, Note: note} }
	log := []book.Event{ago(3*time.Hour, job.Started, "old", ""), ago(2*time.Hour, job.Landed, "old", ""),
		ago(time.Hour, job.Working, "old", ""), ago(time.Hour, book.Broken, "", "no go"), ago(time.Hour, job.Started, "a", ""), ago(time.Hour, job.Started, "b", ""),
		ago(4*time.Minute, job.Started, "new", ""), ago(3*time.Minute, job.Landed, "new", ""),
		ago(2*time.Minute, job.Dropped, "new", ""), ago(time.Minute, job.Dropped, "old", "")}
	part := claudetest.Question("How many?", "One", "Two", "Type something else")
	part2 := strings.Replace(part, "How many", "How large", 1)
	typed := strings.Replace(claudetest.Choose(part, 3), "Type something else", "five", 1)

	for _, all := range []bool{false, true} {
		n := newNews(now.Add(-10*time.Minute), all)

		log := slices.Clone(log)
		for _, look := range []struct {
			adds       []book.Event
			jobs       []JobNow
			want, more string // more is what comes only with all
		}{
			{nil, []JobNow{jobNow("a", job.Working, ""), jobNow("b", job.Working, "")}, "landed new, dropped old, working a, working b",
				""},
			{[]book.Event{ago(0, job.Landed, "a", ""), ago(0, job.Refused, "b", "")}, []JobNow{jobNow("a", job.Landed, ""), jobNow("b", job.Asks, part)},
				"landed a, asks b", "refused b"},
			{[]book.Event{again(ago(0, job.Dropped, "a", ""))}, []JobNow{jobNow("b", job.Asks, part)}, "", ""}, // which only closed its tab
			{[]book.Event{ago(0, job.Done, "c", "why"), again(ago(0, job.Done, "c", "why, and more"))}, nil, "done c", ""},
			{nil, []JobNow{jobNow("b", job.Asks, typed)}, "", ""},
			{nil, []JobNow{jobNow("b", job.Asks, part2)}, "asks b", ""},
			{nil, []JobNow{jobNow("b", job.Working, "")}, "", ""},
			{nil, []JobNow{jobNow("b", job.Asks, part2)}, "asks b", ""},
			{[]book.Event{ago(0, book.Broken, "", "no go")}, nil, "", ""}, // as it was before the watch began
			{[]book.Event{ago(0, book.Broken, "", "no tool, at 10:41")}, nil, "broken lint", ""},
			{[]book.Event{ago(0, book.Broken, "", "no tool, at 10:42")}, nil, "", ""},
			{[]book.Event{ago(0, book.Healthy, "", "")}, nil, "", "healthy lint"},
			{[]book.Event{ago(0, book.Broken, "", "no tool, at 10:44")}, nil, "broken lint", ""},
		} {
			log = append(log, look.adds...)

			var got []string

			for _, e := range n.whatIsNew(look.jobs, log, func(j JobNow) (book.Event, bool) {
				return book.Event{What: j.Needs(), Job: j.ID, Note: j.Note}, j.Waits()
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
	t.Parallel()

	asks := `"state":"blocked","kind":"question","msg":"` + claudetest.AskingStatus("First?") + `",`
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
			t.Parallel()
			r, id := repoWithJob(t)

			err := r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block = "block:1" })
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			playRex(t, r, "case \"$1\" in\n"+c.rex+"\nesac")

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

// TestNewsKnowsWhatItTold checks that whoever follows a job hears which of its reports they were told before, and that
// one who hears of it for the first time as it lands was told none.
func TestNewsKnowsWhatItTold(t *testing.T) {
	t.Parallel()

	now := func(s job.State, reports ...string) []JobNow { return []JobNow{{ID: "a", State: s, Reports: reports}} }
	landed := func(reports ...string) book.Event {
		return book.Event{At: time.Now(), What: string(job.Landed), Job: "a", Reports: reports}
	}
	needs := func(j JobNow) (book.Event, bool) { return j.Event(), j.Waits() }

	n, late := newNews(time.Now(), false), newNews(time.Now(), false)
	n.whatIsNew(nil, nil, needs)
	late.whatIsNew(nil, nil, needs)

	log := []book.Event{landed("built", "repaired", "renamed"), landed("more")}
	for _, look := range []struct {
		jobs  []JobNow
		log   []book.Event
		known []int // in each event that the look tells
	}{
		{now(job.Ready, "built", "repaired"), nil, []int{0}},
		{now(job.Ready, "built", "repaired"), nil, nil},
		{now(job.Working, "built", "repaired"), nil, nil},
		{now(job.Ready, "built", "repaired", "renamed"), nil, []int{2}},
		{now(job.Landed, "built", "repaired", "renamed"), log[:1], []int{3}},
		{now(job.Landed, "more"), log, []int{0}},
	} {
		var known []int
		for _, e := range n.whatIsNew(look.jobs, look.log, needs) {
			known = append(known, e.Known)
		}

		if !slices.Equal(known, look.known) {
			t.Errorf("of a job that is %s with %q, one was told %v reports before, want %v", look.jobs[0].State,
				look.jobs[0].Reports, known, look.known)
		}
	}

	if told := late.whatIsNew(nil, log[:1], needs); len(told) != 1 || told[0].Known != 0 {
		t.Errorf("one who hears of the job only as it lands is told %+v, want all of its reports as new", told)
	}
}

// TestSayReturnsOnceTheJobGoesOn checks that whoever waits for a job right after they answered it does not get the old
// question. The session's hook takes a moment to say that it goes on.
func TestSayReturnsOnceTheJobGoesOn(t *testing.T) {
	t.Parallel()

	for _, was := range []job.State{job.Asks, job.Working} { // one whose session stopped is at work for the book
		t.Run(string(was), func(t *testing.T) {
			t.Parallel()
			r, id := repoWithJob(t)

			err := r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block, j.State = "block:1", was })
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			log := playRex(t, r, `case "$1" in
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

				heard <- r.book.Update(t.Context(), func(b *book.Book) error {
					jobIn(t, b, id).Told(true, "")
					return nil
				})
			}()

			_, err = r.Say(t.Context(), id, "euros")
			if jobs, _, look := r.eye().look(t.Context()); errors.Join(err, look) != nil || jobs[0].Waits() {
				t.Errorf("once Say returned, the job is %+v (%v), want it at work", jobs, errors.Join(err, look))
			}

			if err := <-heard; err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestTheCoordinatorHearsOnlyWhatIsNew checks that the coordinator hears nothing of how the jobs stood as it started,
// since it looks at that itself, and then hears of what comes.
func TestTheCoordinatorHearsOnlyWhatIsNew(t *testing.T) {
	n := newNews(time.Now(), false)
	n.forCoordinator = true

	needs := func(j JobNow) (book.Event, bool) {
		return book.Event{What: string(j.State), Job: j.ID}, j.State == job.Asks
	}
	if got := n.whatIsNew([]JobNow{{ID: "a", State: job.Asks}}, nil, needs); len(got) != 0 {
		t.Errorf("as it starts, the coordinator hears %+v, want nothing", got)
	}

	if got := n.whatIsNew([]JobNow{{ID: "a", State: job.Asks}, {ID: "b", State: job.Asks}}, nil, needs); len(got) != 1 || got[0].Job != "b" {
		t.Errorf("then the coordinator hears %+v, want only that b asks", got)
	}
}

// TestWaitGoesByWhatItWaitedFor checks that work which is dropped does not pass for landed, where the job had landed
// something before its session got more to do.
func TestWaitGoesByWhatItWaitedFor(t *testing.T) {
	t.Parallel()
	r, id := repoWithJob(t)
	playRex(t, r, "exit 1")
	put(t, r.Top, ".git/kiln/log.jsonl", `{"at":"`+time.Now().Add(-time.Hour).Format(time.RFC3339Nano)+
		`","what":"landed","job":"`+id+"\"}\n")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block, j.State = "block:1", job.Asks })
		jobIn(t, b, id).Told(true, "") // which puts it back to work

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

		dropped <- r.book.Update(t.Context(), func(b *book.Book) error {
			b.Remove(id)
			b.Log(book.Event{What: string(job.Dropped), Job: id})

			return nil
		})
	}()

	ctx, cancel := await.Context(t)
	defer cancel()

	if e, err := r.Wait(ctx, id, func(book.Event) error { return nil }); err != nil || e.What != string(job.Dropped) {
		t.Errorf("the wait ends with %q (%v), want %s", e.What, err, job.Dropped)
	}

	if err := <-dropped; err != nil {
		t.Fatal(err)
	}
}

// justNow is how long ago something was that has yet to be. It counts as new however long the test then takes.
const justNow = -time.Hour

// stamped is the part of a status that tells how long ago the program said it.
func stamped(ago time.Duration) string {
	return `"updated_at":"` + time.Now().Add(-ago).Format(time.RFC3339Nano) + `"`
}

// tabThat is what Rex answers of the one tab block:1, where Claude Code says a status.
func tabThat(status string) string {
	return `[{"block":"block:1","records":[{"app":"` + claude.App + `",` + status + `}]}]`
}
