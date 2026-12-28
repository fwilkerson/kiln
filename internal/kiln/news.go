package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/rex"
)

// lookEvery is the time between two looks of [Repo.Wait] and [Repo.Events], as on the board.
const lookEvery = time.Second

// digits differ from one failure of a check to the next for the same reason, as in a time or the number of a process.
var digits = regexp.MustCompile(`[0-9]+`)

// eye looks at jobs once and again, for one who waits for news of them.
type eye struct {
	repo *Repo
	// blind is whether the last look could not see into Rex. Jobs at work then say nothing of what they need.
	blind bool
	// shown is what the tab of each job that asks showed when it was last read.
	shown map[string]shown
}

// news tells what is new since the last look.
type news struct {
	all   bool
	since time.Time
	begun bool
	read  int // how many events of the log it has told of, or passed over
	// broken is the last look of each monitor that is broken.
	broken map[string]Event
	told   told
	// landed holds each job whose work landed, until its session gets more to do. It is over already, so its end tells
	// nothing new.
	landed map[string]bool
}

// shown is a part of a question, as a tab showed it at a time. status is what the session said then.
type shown struct {
	at     time.Time
	status rex.Status
	part   string
	since  time.Time // since when the tab shows no part, where it shows none
}

// told is what each job needed when the last line on that came. See [Event.topic].
type told map[string]string

// topic is what tells one need of a job from the next.
func (e Event) topic() string {
	if e.What == string(Asks) {
		return e.What + " " + claude.Topic(e.Note)
	}

	return e.What + " " + e.Note
}

// Events tells of each job that ends or needs the developer, and of each monitor that broke, until ctx ends. all has it
// tell of each other step too. It begins with what ended since a time, and with each job that is not over. Then
// [Event.What] may be [Working]. For a job that needs the developer, it is what [JobNow.Needs] says, and the note is
// all of what is asked.
func (r *Repo) Events(ctx context.Context, since time.Time, all bool, tell func(Event) error) error {
	n := newNews(since, all)

	eye := r.eye()
	for {
		jobs, log, err := eye.look(ctx)
		if ctx.Err() != nil {
			return nil
		} else if err != nil {
			return err
		}

		for _, e := range n.take(jobs, log, func(j JobNow) (Event, bool) { return eye.needs(ctx, j) }) {
			if err := tell(e); err != nil {
				return err
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(lookEvery):
		}
	}
}

// Wait returns once a job is over, and says how it ended. Until then, it tells each time the job needs the developer,
// as [Repo.Events] does. It is an error where no job had that ID.
func (r *Repo) Wait(ctx context.Context, id string, tell func(Event) error) (Event, error) {
	var started, since time.Time

	told := told{}

	for eye := r.eye(); ; {
		jobs, log, err := eye.look(ctx)
		if err != nil {
			return Event{}, err
		}

		at := slices.IndexFunc(jobs, func(j JobNow) bool { return j.ID == id })
		if at >= 0 && started.IsZero() {
			started = jobs[at].Started
			if !jobs[at].Over() {
				since = jobs[at].Changed // what landed before that is not what this waits for
			}
		}

		// A later job may have taken the ID.
		if at < 0 || jobs[at].Over() || !jobs[at].Started.Equal(started) {
			if e, ok := End(log, id, since); ok {
				return e, nil
			}

			if !started.IsZero() {
				return Event{}, fmt.Errorf("%s is gone, since its session could not start", id)
			}

			_, err := r.Job(id)

			return Event{}, cmp.Or(err, errors.New("the log does not say how "+id+" ended"))
		}

		if e, certain := eye.needs(ctx, jobs[at]); told.adds(e, certain) {
			if err := tell(e); err != nil {
				return Event{}, err
			}
		}

		select {
		case <-ctx.Done():
			return Event{}, ctx.Err()
		case <-time.After(lookEvery):
		}
	}
}

func (r *Repo) eye() *eye {
	return &eye{repo: r, shown: map[string]shown{}}
}

// look returns each job as it is now, and the log. What the book says holds also while Rex does not answer.
func (l *eye) look(ctx context.Context) ([]JobNow, []Event, error) {
	jobs, blind, err := l.repo.jobs(ctx)
	if err != nil {
		return nil, nil, err
	}

	if blind != nil && !l.blind && ctx.Err() == nil && l.repo.Waits != nil {
		l.repo.Waits(fmt.Sprintf("it cannot tell what sessions ask, and tries again each second: %v", blind))
	}

	l.blind = blind != nil
	log, err := l.repo.Log() // after the book, so that it holds the end of each job that is gone from there

	return jobs, log, errors.Join(err, ctx.Err())
}

// needs is what a job needs the developer for, and whether that is certain. The status of a session names only the
// first part of a question, and does so before the tab shows it. So the note is what the tab shows.
func (l *eye) needs(ctx context.Context, j JobNow) (Event, bool) {
	if l.blind && j.State == Working {
		return Event{}, false
	}

	says, _ := j.Says()

	e := j.event(j.Needs(), says)
	e.At = time.Now()
	if e.What != string(Asks) || j.State != Working {
		delete(l.shown, j.ID)
		return e, e.What != ""
	}

	last := l.read(ctx, j)
	e.Note = cmp.Or(last.part, says)

	return e, last.part != "" || e.At.Sub(last.since) >= steady
}

// read is the part of a question that a job's tab shows. A tab may hold megabytes, and a question may wait all night.
// So one that was read stands for some looks, unless the session says something else.
func (l *eye) read(ctx context.Context, j JobNow) shown {
	last := l.shown[j.ID]
	if last.part == "" || !last.status.Same(j.Live) || time.Since(last.at) >= steady {
		screen, _ := l.repo.rex.Screen(ctx, j.Block) // the tab may have closed since

		now := shown{at: time.Now(), status: j.Live, part: claude.Part(screen), since: last.since}
		if last.part != "" || last.since.IsZero() {
			now.since = now.at
		}

		l.shown[j.ID], last = now, now
	}

	return last
}

// take returns what there is to tell of a look. needs is [eye.needs].
func (n *news) take(jobs []JobNow, log []Event, needs func(JobNow) (Event, bool)) []Event {
	begins := !n.begun

	var tell []Event

	for _, e := range log[n.read:] {
		broke := n.trackMonitorAndReturnIfNewlyBroken(e)
		switch State(e.What) {
		case Asks, Stuck, Ready: // which the jobs below tell, for as long as it is so
			continue
		case Landed, Done, State(Dropped):
			over := n.landed[e.Job]
			n.landed[e.Job] = e.What == string(Landed)
			if over && !n.landed[e.Job] {
				continue
			}
		case Broken:
			if !broke {
				continue
			}
		default:
			if e.What == Started || e.What == string(Working) {
				delete(n.landed, e.Job)
			}

			if !n.all {
				continue
			}
		}

		if !begins {
			tell = append(tell, e)
		}
	}

	n.begun, n.read = true, len(log)
	if begins {
		tell = Ends(after(log, n.since))
		for _, e := range n.broken {
			if !e.At.Before(n.since) {
				tell = append(tell, e)
			}
		}

		slices.Reverse(tell) // the ends come with the newest first
		slices.SortStableFunc(tell, func(a, b Event) int { return a.At.Compare(b.At) })
	}

	for _, j := range jobs {
		e, certain := needs(j)
		switch {
		case n.told.adds(e, certain):
			tell = append(tell, e)
		case begins && !certain && !j.Over():
			works := j.event(string(Working), "")
			works.At = time.Now()
			tell = append(tell, works)
		}
	}

	return tell
}

// trackMonitorAndReturnIfNewlyBroken takes an event of the log, and returns whether it says that a monitor just broke,
// so that the developer hears of that once. A monitor is broken where its check could not run, or no session could
// start on what it found. It is not newly so where its last check broke for the same reason, also if a number in the
// reason differs, such as a time. The function keeps how each monitor's last check ended, so it has to get each event
// once, in order.
func (n *news) trackMonitorAndReturnIfNewlyBroken(e Event) bool {
	if e.Job != "" || e.From == "" {
		return false
	}

	was, ok := n.broken[e.From]
	if e.What != Broken {
		delete(n.broken, e.From)
		return false
	}

	n.broken[e.From] = e

	return !ok || digits.ReplaceAllString(was.Note, "") != digits.ReplaceAllString(e.Note, "")
}

// adds is whether what [eye.needs] returned is news. A job that needs nothing for a while may need the same again.
func (t told) adds(e Event, certain bool) bool {
	if !certain {
		if e.What == "" {
			delete(t, e.Job)
		}

		return false
	}

	was := t[e.Job]
	t[e.Job] = e.topic()

	return was != t[e.Job]
}

// End is how the last job with an ID ended, going by what happened since a time. It is false where none ended since.
func End(log []Event, id string, since time.Time) (Event, bool) {
	ends := Ends(after(log, since))

	at := slices.IndexFunc(ends, func(e Event) bool { return e.Job == id })
	if at < 0 {
		return Event{}, false
	}

	return ends[at], true
}

// after is the part of the log since a time.
func after(log []Event, since time.Time) []Event {
	at := slices.IndexFunc(log, func(e Event) bool { return !e.At.Before(since) })
	if at < 0 {
		return nil
	}

	return log[at:]
}

func newNews(since time.Time, all bool) *news {
	return &news{all: all, since: since, broken: map[string]Event{}, told: told{},
		landed: map[string]bool{}}
}
