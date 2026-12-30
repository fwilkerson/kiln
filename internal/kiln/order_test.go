package kiln

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestAJobKeepsItsEffort checks that the session of a job has the effort that someone asked for each time that its tab
// opens, and not that of its agent, until someone asks for another. That one counts from the next time on.
func TestAJobKeepsItsEffort(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{pluginDir + "/agents/builder.md": "---\neffort: medium\n---\nBuild it.\n"})
	log := playRex(t, r, opensTabs+"\n[ \"$1\" != send ] || exit 3") // each tab is closed again at once

	for _, c := range []struct {
		does  string
		text  string
		order Order
		want  string // the effort of each tab so far
		later bool   // whether its session gets the effort only later
	}{
		{"waits", "# Tip", Order{After: []string{id}, Effort: "max"}, "", false},
		{"waits with another effort", "# Tip", Order{After: []string{id}, Effort: "high"}, "", false},
		{"starts", "# Tip", Order{}, "high", false},
		{"hears of a new version", "# Tip, rounded", Order{}, "high high", false},
		{"gets another effort", "# Tip, rounded", Order{Effort: "low"}, "high high", true},
		{"hears of the next version", "# Tip, halved", Order{}, "high high low", false},
		{"hears of one with another effort", "# Tip, doubled", Order{Effort: "max"}, "high high low max", false},
	} {
		put(t, r.Top, settings.Specs+"/tip.md", c.text+"\n")

		j, err := r.Build(t.Context(), "tip", c.order)
		if err != nil {
			t.Fatalf("%s: %v", c.does, err)
		}

		if j.EffortWaits() != c.later {
			t.Errorf("%s: the effort waits for the next tab: %t, want %t", c.does, !c.later, c.later)
		}

		ran, _ := os.ReadFile(log) // there is none before Rex has run

		var got []string
		for _, set := range regexp.MustCompile(`KILN_EFFORT=(\w*)`).FindAllStringSubmatch(string(ran), -1) {
			got = append(got, set[1])
		}

		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: its tabs opened at %q, want %q", c.does, got, c.want)
		}
	}
}

// TestAJobStartsOnceOthersLanded checks that a job which waits for two others starts by itself once the second landed,
// from a main that holds the work, and on the spec as main holds it by then. Nobody has to be there.
func TestAJobStartsOnceOthersLanded(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	log := playRex(t, r, opensTabs)
	spec := settings.Specs + "/tip.md"

	put(t, r.Top, settings.Specs+"/web.md", "# Web\n")
	put(t, r.Top, spec, "# Tip\n")

	if _, err := r.Build(t.Context(), "web", Order{}); err != nil {
		t.Fatal(err)
	}

	if _, err := r.Build(t.Context(), "tip", Order{After: []string{id, "web"}}); err != nil {
		t.Fatal(err)
	}

	commit(t, r.Top, map[string]string{spec: "# Tip, rounded\n"})

	for _, c := range []struct {
		lands string
		work  map[string]string
		says  string
	}{
		{id, fixed, "waits for web to land"},
		{"web", map[string]string{"web.go": "package shop\n"}, ""},
	} {
		if j := nowOf(t, r, "tip"); j.State != job.Queued || r.worktree("tip").Exists() {
			t.Fatalf("before %s lands, tip is %s, want it to wait with no worktree", c.lands, j.State)
		}

		commit(t, r.Tree(c.lands), c.work)
		hears(t, r, c.lands, claudetest.Stops(said))
		r.AwaitDetached()

		if says, _ := nowOf(t, r, "tip").Says(); c.says != "" && says != c.says {
			t.Errorf("once %s landed, the board says of tip %q, want %q", c.lands, says, c.says)
		}
	}

	j := nowOf(t, r, "tip")
	if text, err := r.Source(t.Context(), j.Facts); err != nil || j.State != job.Working || !strings.HasPrefix(text, "# Tip, rounded") {
		t.Errorf("tip is %s, on the spec %q (%v), want it at work on what main holds now", j.State, text, err)
	}

	if _, err := os.Stat(r.Tree("tip") + "/web.go"); err != nil {
		t.Errorf("tip starts without the work that it waited for: %v", err)
	}

	if ran, err := os.ReadFile(log); err != nil || strings.Count(string(ran), "KILN_JOB=tip") != 1 {
		t.Errorf("want one tab for tip (%v). Rex ran:\n%s", err, ran)
	}
}

// TestAJobWhoseTurnCameStarts checks that the next kiln that looks starts a job whose turn came as none was there to
// start it, also where Rex fails at first. One whose spec is gone waits for someone, and is not tried again at each look.
func TestAJobWhoseTurnCameStarts(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{settings.Specs + "/tip.md": "# Tip\n"})

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		for _, id := range []string{"tip", "gone"} {
			b.Add(job.NewQueued(job.Task{ID: id, From: id, Spec: true, Source: settings.Specs + "/" + id + ".md"}, nil))
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	busy := filepath.Join(t.TempDir(), "busy")
	playRex(t, r, `if [ "$1" = new ] && [ ! -e '`+busy+`' ]; then touch '`+busy+`'; echo "Rex wakes" >&2; exit 1; fi
`+opensTabs)

	for range 2 {
		if err := r.Settle(t.Context()); err != nil {
			t.Fatal(err)
		}

		r.AwaitDetached()
	}

	if _, err := os.Stat(busy); err != nil {
		t.Fatalf("Rex never failed: %v", err)
	}

	if j := nowOf(t, r, "tip"); j.State != job.Working || j.Block == "" {
		t.Errorf("tip is %s in the tab %q, want it at work in one", j.State, j.Block)
	}

	gone := nowOf(t, r, "gone")
	if says, _ := gone.Says(); gone.Needs() != string(job.Stuck) || !strings.Contains(says, "main no longer holds") {
		t.Errorf("a job with no spec needs %q and says %q, want it to wait for someone", gone.Needs(), says)
	}

	log, err := r.book.Log()
	if tries := slices.DeleteFunc(log, func(e book.Event) bool { return e.What != string(job.Stuck) }); err != nil || len(tries) != 1 {
		t.Errorf("kiln tried %d times to start it (%v), want once", len(tries), err)
	}
}

// TestLandingsWaitForTheLast checks that kiln news keeps a landing while another job is at work, tells it with what
// needs someone, and tells the last ones by itself.
func TestLandingsWaitForTheLast(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, "echo '"+tabThat(`"state":"working"`)+"'")
	change(t, r, id, func(j *job.Facts) { j.Requested, j.Block = true, "block:1" })

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		b.Coordinator.Opens("")
		b.Coordinator.Started("mine", "block:1", "")

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	event := func(id string) book.Event {
		return book.Event{At: time.Now(), What: string(job.Landed), Job: id, Requested: true}
	}
	landed := func(ids ...string) func(*book.Book) error {
		return func(b *book.Book) error {
			for _, id := range ids {
				b.Log(event(id))
			}

			return nil
		}
	}

	heard := make(chan string, 9)

	go func() {
		_ = r.News(t.Context(), func(events []book.Event) error {
			known := 0
			for _, e := range events {
				known += e.Known
			}

			heard <- fmt.Sprintf("%s, %d reports known", inBrief(events), known)

			return nil
		})
	}()

	if err := r.book.Update(t.Context(), landed("a", "b")); err != nil {
		t.Fatal(err)
	}

	select {
	case text := <-heard:
		t.Errorf("while a job is at work, the coordinator is woken for %q", text)
	case <-time.After(2 * lookEvery):
	}

	next := func() string {
		ctx, cancel := await.Context(t)
		defer cancel()

		select {
		case text := <-heard:
			return text
		case <-ctx.Done():
			return "nothing"
		}
	}

	change(t, r, id, func(j *job.Facts) { j.State, j.Reports = job.Asks, []string{"Which rate?"} })

	if text := next(); text != "a landed, b landed, "+id+" asks, 0 reports known" {
		t.Errorf("as a job asks, the coordinator hears %q, want the landings before that too", text)
	}

	if err := r.book.Update(t.Context(), func(b *book.Book) error {
		e := event(id)
		e.Reports = []string{"Which rate?", "It is there."}
		b.Log(e)

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if text := next(); text != id+" landed, 1 reports known" {
		t.Errorf("once only a job that asks is left, the coordinator hears %q, want that it landed, and which report it knows", text)
	}

	await.Until(t, "the book to know what it heard", func() bool {
		b, err := r.book.Read()
		return err == nil && len(b.Unheard) == 0
	})
}

// TestNoLandingIsLost checks that the coordinator hears of each landing once: with the next message, whoever writes it,
// or from kiln news, and also after a compaction, or where a new session took its place. A session that it runs takes
// none of its news.
func TestNoLandingIsLost(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, "echo '{}'")

	lands := func(more string) {
		t.Helper()

		err := r.book.Update(t.Context(), func(b *book.Book) error {
			j := jobtest.New(t, job.Facts{ID: more, State: job.Working, Lands: "work", Requested: true})
			b.Add(j)
			j.Decide(job.Verdict{Landed: "work"}, "work", 0, true, 1)

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		if err := r.book.Update(t.Context(), func(b *book.Book) error {
			jobIn(t, b, more).NothingToLand("It is there.") // which its session adds, and is no news
			jobIn(t, b, more).Drop()                        // which only closes its tab
			b.Remove(more)

			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	change(t, r, id, func(j *job.Facts) { j.Requested = true })
	lands("before") // there is no coordinator yet
	opens(t, r, "")
	coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("mine"))

	for _, c := range []struct {
		name string
		does func()
		by   claudetest.Event
		in   string
	}{
		{"typed", func() {}, claudetest.Prompted("How is it?"), "mine"},
		{"answered", func() {}, claudetest.Answered("Euros"), "mine"},
		{"an-agent-ended", func() {}, claudetest.BackgroundEnded("a", claudetest.Completed), "mine"},
		{"compacted", func() { coordinatorHears(t, r, claudetest.Starts(claudetest.Compacted).In("mine")) },
			claudetest.Prompted("Go on."), "mine"},
		{"closed", func() {
			coordinatorHears(t, r, claudetest.Closes().In("mine"))
			lands("while-closed")
			opens(t, r, "")
			coordinatorHears(t, r, claudetest.Starts(claudetest.New).In("next"))
		}, claudetest.Prompted(beginCoordinating), "next"},
	} {
		lands(c.name)
		c.does()

		if got := coordinatorHears(t, r, c.by.In("another that it runs")); got != "" {
			t.Errorf("%s: a session that it runs hears %q", c.name, got)
		}

		got := coordinatorHears(t, r, c.by.In(c.in))
		want := c.name + " landed"

		if c.name == "closed" {
			want += ", while-closed landed"
		}

		event, _ := c.by["hook_event_name"].(string)
		if !strings.Contains(got, want+`"`) || strings.Count(got, " landed") != strings.Count(want, " landed") ||
			!strings.Contains(got, `"hookEventName":"`+event+`"`) {
			t.Errorf("%s: the coordinator hears %q, want just %q for %s", c.name, got, want, event)
		}

		if got := coordinatorHears(t, r, c.by.In(c.in)); got != "" {
			t.Errorf("%s: with the message after that, it hears %q, want nothing", c.name, got)
		}
	}
}

// TestOrdersThatCannotBe checks that an order which would never let a job start is refused with the reason, before the
// spec is approved. One that landed holds nothing up, also once it left the book.
func TestOrdersThatCannotBe(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	playRex(t, r, opensTabs)

	for _, spec := range []string{"a", "b", "draft", "new"} {
		put(t, r.Top, settings.Specs+"/"+spec+".md", "# "+spec+"\n")
	}

	at := time.Now().Add(-time.Hour).Format(time.RFC3339)
	put(t, r.Top, ".git/kiln/log.jsonl", `{"at":"`+at+`","what":"landed","job":"old"}
{"at":"`+at+`","what":"landed","job":"draft"}
{"at":"`+at+`","what":"dropped","job":"off"}
`)

	for _, spec := range []string{"a", "b"} {
		if _, err := r.Build(t.Context(), spec, Order{After: []string{id}}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := r.Build(t.Context(), "b", Order{After: []string{"a"}}); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ spec, after, want string }{
		{"new", "none", "no job is named none"},
		{"new", "draft", "no job is named draft"}, // whose spec is there again
		{"new", "off", "was dropped"},
		{"new", "new", "circle"},
		{"a", "b", "a would wait for b, which waits for a"},
	} {
		if _, err := r.Build(t.Context(), c.spec, Order{After: []string{c.after}}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s after %s gives %v, want %q in it", c.spec, c.after, err, c.want)
		}
	}

	if _, err := r.git.MainFile(t.Context(), settings.Specs+"/new.md"); err == nil {
		t.Error("a build that was refused put its spec on main")
	}

	// Someone asked the session of a job that landed something since.
	change(t, r, id, func(j *job.Facts) { j.Landed, j.State = "a commit", job.Asks })

	if _, err := r.Build(t.Context(), "a", Order{After: []string{"old", id}}); err != nil {
		t.Fatal(err)
	}

	if j := nowOf(t, r, "a"); j.State != job.Working {
		t.Errorf("after a job that landed, a is %s, want it at work", j.State)
	}
}

// TestWhatNeverLandsHoldsUp checks that a job does not start where one that it waits for ended with no landing. Someone
// hears of that, and can have it start at once with the same command. Its words are still there then.
func TestWhatNeverLandsHoldsUp(t *testing.T) {
	t.Parallel()

	for name, ends := range map[string]func(*job.Job){
		"dropped":         func(j *job.Job) { j.Drop() },
		"nothing to land": func(j *job.Job) { j.NothingToLand("it is there") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
			log := playRex(t, r, opensTabs)
			commit(t, r.Top, map[string]string{settings.Monitors + "/bugs.md": bugsMonitor, "bugs/a.md": "# A\n"})

			const words = "Leave the counter to web."
			if _, err := r.RunOne(t.Context(), "bugs", "bugs/a.md", words, Order{After: []string{id}}); err != nil {
				t.Fatal(err)
			}

			for _, state := range []job.State{job.Ready, job.Asks, job.Stuck} {
				change(t, r, id, func(j *job.Facts) { j.State = state })

				if needs := nowOf(t, r, "bugs-a").Needs(); needs != "" {
					t.Errorf("while the other one is %s, it needs someone for %q, want it to wait", state, needs)
				}
			}

			change(t, r, id, func(j *job.Facts) { j.State = job.Working })

			if err := r.book.Update(t.Context(), func(b *book.Book) error { ends(jobIn(t, b, id)); return nil }); err != nil {
				t.Fatal(err)
			}

			tick(t, r)

			if j := nowOf(t, r, "bugs-a"); j.State != job.Queued || j.Needs() != string(job.Stuck) {
				t.Errorf("it is %s, and needs someone for %q, want it to wait for someone", j.State, j.Needs())
			}

			if _, err := r.RunOne(t.Context(), "bugs", "bugs/a.md", "", Order{}); err != nil {
				t.Fatal(err)
			}

			if ran, err := os.ReadFile(log); err != nil || !strings.Contains(string(ran), words) {
				t.Errorf("the session does not hear %q (%v). Rex ran:\n%s", words, err, ran)
			}
		})
	}
}

// TestWhenTheCoordinatorIsWoken checks that landings wake it once no job that someone asked for goes on by itself, and
// that a job which waits for someone holds no news back, and neither does one that waits for that.
func TestWhenTheCoordinatorIsWoken(t *testing.T) {
	t.Parallel()

	named := func(id string, s job.State, after ...job.Awaited) JobNow {
		return JobNow{ID: id, Requested: true, State: s, After: after}
	}
	on := func(id string) job.Awaited { return job.Awaited{ID: id} }
	landed, byItself := []book.Event{{Job: "x", Requested: true}}, []book.Event{{Job: "y"}}

	for _, c := range []struct {
		name    string
		unheard []book.Event
		jobs    []JobNow
		want    bool
	}{
		{"nothing ended", nil, nil, false},
		{"the last one landed", landed, []JobNow{named("x", job.Landed)}, true},
		{"another is at work", landed, []JobNow{named("a", job.Working)}, false},
		{"another is about to start", landed, []JobNow{named("a", job.Queued)}, false},
		{"one waits for one at work", landed, []JobNow{{ID: "m", State: job.Working}, named("a", job.Queued, on("m"))}, false},
		{"one waits for an accept, and another for that", landed,
			[]JobNow{named("a", job.Ready), named("b", job.Queued, on("a")), named("c", job.Queued, on("b"))}, true},
		{"one waits for a job that was dropped", landed,
			[]JobNow{named("b", job.Queued, job.Awaited{ID: "a", Ended: "dropped"})}, true},
		{"a monitor's own job is at work", landed, []JobNow{{ID: "m", State: job.Working}}, true},
		{"a monitor's own job landed", byItself, nil, false},
	} {
		needing := map[string]bool{}
		for _, j := range c.jobs {
			needing[j.ID] = j.Waits()
		}

		if got := isTimeToTell(c.unheard, c.jobs, needing); got != c.want {
			t.Errorf("%s: the coordinator is woken: %t, want %t", c.name, got, c.want)
		}
	}
}

// nowOf is a job as the board has it.
func nowOf(t *testing.T, r *Repo, id string) JobNow {
	t.Helper()

	jobs, _, err := r.jobs(t.Context())
	at := slices.IndexFunc(jobs, func(j JobNow) bool { return j.ID == id })

	if err != nil || at < 0 {
		t.Fatalf("there is no job %s (%v)", id, err)
	}

	return jobs[at]
}
