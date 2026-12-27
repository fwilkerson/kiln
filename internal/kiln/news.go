package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	// lookEvery is the time between two looks of [Repo.Wait] and [Repo.Events], as on the board.
	lookEvery = time.Second
	// steady is how long a job has to look [Stopped] before anyone hears so. A session is idle for a moment as it
	// starts, and has no tab before that.
	steady = 5 * time.Second
)

// digits differ from one failure of a check to the next for the same reason, as in a time or the number of a process.
var digits = regexp.MustCompile(`[0-9]+`)

// keysLine matches the last line of a question, on the keys that Claude Code takes there, and the name of the session
// below it.
var keysLine = regexp.MustCompile(`\n[^\n]*\besc to cancel\s*(?:─+ .* ─+\s*)?$`)

// ticked matches what changes on the screen of a question while a person chooses.
var ticked = regexp.MustCompile(`[✔☐☒❯←→]`)

// eye looks at jobs once and again, for one who waits for news of them.
type eye struct {
	repo *Repo
	// blind is whether the last look could not see into Rex. Jobs at work then say nothing of what they need.
	blind bool
	// since is when each job began to look [Stopped], or to ask what its tab does not show.
	since map[string]time.Time
}

// news tells what is new since the last look.
type news struct {
	all   bool
	since time.Time
	begun bool
	read  int // how many events of the log it has told of, or passed over
	// broken is the last look of each monitor that is broken.
	broken map[string]Event
	// told is what each job needed when the last line on that came. See [Event.topic].
	told map[string]string
}

// topic is what tells one need of a job from the next. For a question, it leaves out the answers, since those change
// while the developer chooses.
func (e Event) topic() string {
	about := e.Note
	if at := firstChoice.FindStringIndex(about); e.What == string(Asks) && at != nil {
		about = about[:at[0]]
	}

	return e.What + " " + squeezed(ticked.ReplaceAllString(about, ""))
}

// Events tells of each job that ends or needs the developer, and of each monitor that broke, until ctx ends. all has it
// tell of each other step too. It begins with what ended since a time, and with each job that is not over. Then
// [Event.What] may be [Working]. For a job that needs the developer, it is what [JobNow.Needs] says, and the note is
// all of what is asked.
func (r *Repo) Events(ctx context.Context, since time.Time, all bool, tell func(Event) error) error {
	n := news{all: all, since: since, broken: map[string]Event{}, told: map[string]string{}}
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

// Wait returns once a job is over or needs the developer, and says which, as [Repo.Events] does. It is an error where
// no job had that ID.
func (r *Repo) Wait(ctx context.Context, id string) (Event, error) {
	var started time.Time
	for eye := r.eye(); ; {
		jobs, log, err := eye.look(ctx)
		if err != nil {
			return Event{}, err
		}

		at := slices.IndexFunc(jobs, func(j JobNow) bool { return j.ID == id })
		if at >= 0 && started.IsZero() {
			started = jobs[at].Started
		}

		// A later job may have taken the ID.
		if at < 0 || jobs[at].Over() || !jobs[at].Started.Equal(started) {
			if e, ok := End(log, id, started); ok {
				return e, nil
			}

			if !started.IsZero() {
				return Event{}, fmt.Errorf("%s is gone, since its session could not start", id)
			}

			_, err := r.Job(id)
			return Event{}, cmp.Or(err, errors.New("the log does not say how "+id+" ended"))
		}

		if e, ok := eye.needs(ctx, jobs[at]); ok {
			return e, nil
		}

		select {
		case <-ctx.Done():
			return Event{}, ctx.Err()
		case <-time.After(lookEvery):
		}
	}
}

func (r *Repo) eye() *eye { return &eye{repo: r, since: map[string]time.Time{}} }

// look returns each job as it is now, and the log. It asks Rex only where a job is at work. What the book says holds
// also while Rex does not answer.
func (l *eye) look(ctx context.Context) ([]JobNow, []Event, error) {
	b, err := l.repo.read()
	if err != nil {
		return nil, nil, err
	}

	var programs []rex.Program
	works := func(j *Job) bool { return j.State == Working }
	if slices.ContainsFunc(slices.Collect(maps.Values(b.Jobs)), works) {
		programs, err = l.repo.rex.All(ctx)
		if err != nil && !l.blind && ctx.Err() == nil && l.repo.Waits != nil {
			l.repo.Waits(fmt.Sprintf("it cannot tell what sessions ask, and tries again each second: %v", err))
		}

		l.blind = err != nil
	}

	jobs, _ := b.now(programs, func() bool { return !l.repo.scheduled(ctx, b) })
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
	e := Event{At: time.Now(), What: j.Needs(), Job: j.ID, From: j.From, Note: says}
	certain := e.What != Stopped
	if e.What == string(Asks) && j.State == Working {
		screen, _ := l.repo.rex.Screen(ctx, j.Block) // the tab may have closed since
		part := asked(screen)
		e.Note, certain = cmp.Or(part, says), part != ""
	}

	if e.What == "" || certain {
		delete(l.since, j.ID)
		return e, certain && e.What != ""
	}

	if l.since[j.ID].IsZero() {
		l.since[j.ID] = e.At
	}

	return e, e.At.Sub(l.since[j.ID]) >= steady
}

// breaks notes the look of a monitor, and is whether that broke for another reason than the look before it.
func (n *news) breaks(e Event) bool {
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

// take returns what there is to tell of a look. needs is [eye.needs].
func (n *news) take(jobs []JobNow, log []Event, needs func(JobNow) (Event, bool)) []Event {
	begins := !n.begun
	var tell []Event
	for i, e := range log[n.read:] {
		broke := n.breaks(e)
		switch State(e.What) {
		case Asks, Stuck, Ready: // which the jobs below tell, for as long as it is so
			continue
		case Landed, Done, State(Dropped):
			// Work that landed did so whatever became of the job later.
			e, _ = End(log[:n.read+i+1], e.Job, time.Time{})
		case Broken:
			if !broke {
				continue
			}
		default:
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
		tell = append(Ends(log), slices.Collect(maps.Values(n.broken))...)
		tell = slices.DeleteFunc(tell, func(e Event) bool { return e.At.Before(n.since) })
		slices.Reverse(tell) // the ends come with the newest first
		slices.SortStableFunc(tell, func(a, b Event) int { return a.At.Compare(b.At) })
	}

	for _, j := range jobs {
		e, certain := needs(j)
		switch {
		case certain && n.told[j.ID] != e.topic():
			n.told[j.ID] = e.topic()
			tell = append(tell, e)
		case certain:
		case begins && !j.Over():
			tell = append(tell, Event{At: time.Now(), What: string(Working), Job: j.ID, From: j.From})
		case e.What == "" && e.Job != "":
			delete(n.told, j.ID)
		}
	}

	return tell
}

// End is how the last job with an ID ended, and false where none did after a time.
func End(log []Event, id string, after time.Time) (Event, bool) {
	for _, e := range Ends(log) {
		if e.Job == id {
			return e, !e.At.Before(after)
		}
	}

	return Event{}, false
}

// asked is the part of a question that a session's screen shows, with its answers and without the keys. It is "" for a
// screen that shows none.
func asked(screen string) string {
	return strings.TrimSpace(keysLine.ReplaceAllString(Question(screen), ""))
}
