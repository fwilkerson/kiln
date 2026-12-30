package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex"
)

// Events tells of each job that ends or needs the developer, and of each monitor that broke, until ctx ends. all has it
// tell of each other step too. It begins with what ended since a time, and with each job that is not over. Then
// the event's What may be [job.Working]. For a job that needs the developer, it is what [JobNow.Needs] says, and the
// note is all of what is asked.
func (r *Repo) Events(ctx context.Context, since time.Time, all bool, tell func(book.Event) error) error {
	return r.tellNews(ctx, newNews(since, all), func(_ []JobNow, events []book.Event) error {
		for _, e := range events {
			if err := tell(e); err != nil {
				return err
			}
		}

		return nil
	})
}

// KeepNews keeps news that is too long to tell the coordinator in a file of its own, for it to read there. The file is
// named from the top of the repository.
func (r *Repo) KeepNews(news string) (file string, err error) {
	file, err = r.book.KeepNews(news)
	if from, outside := filepath.Rel(r.Top, file); outside == nil {
		file = from
	}

	return file, err
}

// News tells the coordinator what it has to act on, as [Repo.Events] does: what a job needs someone for, and a monitor
// that broke. It looked at the jobs itself as it started, so News tells only of what comes after that. A look that
// fails does not end it, since nobody would start it again.
//
// Each call of tell costs a turn of the coordinator. So how a job ended waits in the book until something else is told,
// or until no job that someone asked for goes on by itself. [Repo.HookCoordinator] tells it too, as the coordinator
// gets a message.
func (r *Repo) News(ctx context.Context, tell func([]book.Event) error) error {
	n := newNews(time.Now(), false)
	n.forCoordinator = true

	var untold []book.Event // what a look found, until the coordinator heard of it

	for {
		var deaf error

		_ = r.tellNews(ctx, n, func(jobs []JobNow, events []book.Event) error {
			untold = append(untold, events...)

			b, err := r.book.Read()
			if err != nil || len(untold) == 0 && !isTimeToTell(b.Unheard, jobs, n.needing) {
				return err
			}

			return r.tellUnheard(ctx, func(unheard []book.Event) error {
				known := maps.Clone(n.told)
				for i, e := range unheard {
					unheard[i] = known.markKnown(e)
				}

				if all := append(unheard, untold...); len(all) > 0 {
					deaf = tell(all)
				}

				if deaf == nil {
					n.told, untold = known, nil
				}

				return deaf
			})
		})
		if ctx.Err() != nil || deaf != nil {
			return deaf
		}

		time.Sleep(lookEvery)
	}
}

// Wait returns once a job is over, and says how it ended. Until then, it tells each time the job needs the developer,
// as [Repo.Events] does. It is an error where no job had that ID.
func (r *Repo) Wait(ctx context.Context, id string, tell func(book.Event) error) (book.Event, error) {
	var (
		started, since time.Time
		queued         bool
	)

	told := told{}

	for eye := r.eye(); ; {
		jobs, log, err := eye.look(ctx)
		if err != nil {
			return book.Event{}, err
		}

		at := slices.IndexFunc(jobs, func(j JobNow) bool { return j.ID == id })
		if at >= 0 && (started.IsZero() || queued) { // a job that waited starts anew as its turn comes
			started, queued = jobs[at].Started, jobs[at].State == job.Queued
			if !jobs[at].Over() {
				since = jobs[at].Changed // what landed before that is not what this waits for
			}
		}

		// A later job may have taken the ID.
		if at < 0 || jobs[at].Over() || !jobs[at].Started.Equal(started) {
			if e, ok := book.End(log, id, since); ok {
				return told.markKnown(e), nil
			}

			if !started.IsZero() {
				return book.Event{}, fmt.Errorf("%s is gone, since its session could not start", id)
			}

			_, err := r.Job(id)

			return book.Event{}, cmp.Or(err, errors.New("the log does not say how "+id+" ended"))
		}

		if e, certain := eye.needs(ctx, jobs[at]); told.note(e, certain) {
			if err := tell(told.markKnown(e)); err != nil {
				return book.Event{}, err
			}
		}

		select {
		case <-ctx.Done():
			return book.Event{}, ctx.Err()
		case <-time.After(lookEvery):
		}
	}
}

// lookEvery is the time between two looks of [Repo.Wait] and [Repo.Events], as on the board.
const lookEvery = time.Second

// digits differ from one failure of a check to the next for the same reason, as in a time or the number of a process.
var digits = regexp.MustCompile(`[0-9]+`)

// eye looks at jobs once and again, for one who waits for news of them.
type eye struct {
	repo *Repo
	// blind is whether the last look could not see into Rex. Jobs at work then say nothing of what they need.
	blind bool
	// stalled is whether the last look could not go on with what another kiln left.
	stalled bool
	// shown is what the tab of each job that asks showed when it was last read.
	shown map[string]shown
}

// heard is what one heard of a job: what it needed when the last line on that came, as [topic] has it, or "" once it
// needs nothing, and its reports.
type heard struct {
	topic   string
	reports []string
}

// news tells what is new since the last look.
type news struct {
	all   bool
	since time.Time
	begun bool
	// forCoordinator is whether it is for the coordinator. It then tells nothing of what the first look finds, and
	// nothing of how jobs ended, which the book keeps for that one.
	forCoordinator bool
	// needing holds the ID of each job that needed someone at the last look.
	needing map[string]bool
	read    int // how many events of the log it has told of, or passed over
	// broken is the last look of each monitor that is broken.
	broken map[string]book.Event
	told   told
}

// shown is a part of a question, as a tab showed it at a time. status is what the session said then.
type shown struct {
	at     time.Time
	status rex.Status
	part   string
	since  time.Time // since when the tab shows no part, where it shows none
}

// told is what one who waits for news heard of each job.
type told map[string]heard

func (r *Repo) eye() *eye {
	return &eye{repo: r, shown: map[string]shown{}}
}

// tellNews tells what is new at each look, if anything, and which jobs there are, until ctx ends or a look fails.
func (r *Repo) tellNews(ctx context.Context, n *news, tell func([]JobNow, []book.Event) error) error {
	eye := r.eye()
	for {
		jobs, log, err := eye.look(ctx)
		if ctx.Err() != nil {
			return nil
		} else if err != nil {
			return err
		}

		events := n.whatIsNew(jobs, log, func(j JobNow) (book.Event, bool) { return eye.needs(ctx, j) })
		if err := tell(jobs, events); err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(lookEvery):
		}
	}
}

// tellUnheard calls tell with how each job ended of which the coordinator has yet to hear, which may be none. It notes
// that the coordinator heard once tell returns without an error. A kiln that is killed in between has the next one tell
// it again, which is better than never.
func (r *Repo) tellUnheard(ctx context.Context, tell func(unheard []book.Event) error) error {
	unlock, err := r.book.Lock(ctx, book.TellingUnheard()) // or two would tell the same
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	if err := tell(slices.Clone(b.Unheard)); err != nil || len(b.Unheard) == 0 {
		return err
	}

	return r.book.Update(context.WithoutCancel(ctx), func(now *book.Book) error {
		now.HasHeard(b.Unheard)
		return nil
	})
}

// look returns each job as it is now, and the log. What the book says holds also while Rex does not answer. It has
// work go on first, since a job may need nobody only because kiln goes on with it, and no other kiln may run. It leaves
// the jobs that are over to [Repo.Settle], which may take long, and which nobody has to wait for.
func (l *eye) look(ctx context.Context) ([]JobNow, []book.Event, error) {
	stalled := l.repo.resume(ctx)

	jobs, blind, err := l.repo.jobs(ctx)
	if err != nil {
		return nil, nil, err
	}

	l.warn(ctx, &l.stalled, "go on with what another kiln left", stalled)
	l.warn(ctx, &l.blind, "tell what sessions ask", blind)

	log, err := l.repo.book.Log() // after the book, so that it holds the end of each job that is gone from there

	return jobs, log, errors.Join(err, ctx.Err())
}

// needs is what a job needs the developer for, and whether that is certain. The status of a session names only the
// first part of a question, and does so before the tab shows it. So the note is what the tab shows.
func (l *eye) needs(ctx context.Context, j JobNow) (book.Event, bool) {
	if l.blind && j.State == job.Working {
		return book.Event{}, false
	}

	e := j.Event()
	if e.What != string(job.Asks) || j.State != job.Working {
		delete(l.shown, j.ID)
		return e, e.What != ""
	}

	last := l.read(ctx, j)
	e.Note = cmp.Or(last.part, e.Note)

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

// warn says what a look could not do, and why, unless the look before could not either. failed is whether that one
// could not, and then whether this one could not.
func (l *eye) warn(ctx context.Context, failed *bool, what string, err error) {
	if err != nil && !*failed && ctx.Err() == nil && l.repo.Waits != nil {
		l.repo.Waits(fmt.Sprintf("it cannot %s, and tries again each second: %v", what, err))
	}

	*failed = err != nil
}

// justBroke is whether an event says that a monitor broke, and not for the same reason as its last check. A number in
// the reason may differ, such as a time. It notes each monitor that is broken, so it has to get each event of the log
// once, in order.
func (n *news) justBroke(e book.Event) bool {
	if e.Job != "" || e.From == "" {
		return false
	}

	was, ok := n.broken[e.From]
	if e.What != book.Broken {
		delete(n.broken, e.From)
		return false
	}

	n.broken[e.From] = e

	return !ok || digits.ReplaceAllString(was.Note, "") != digits.ReplaceAllString(e.Note, "")
}

// whatIsNew returns what a look found that was not told yet, and notes it as told. needs is [eye.needs].
func (n *news) whatIsNew(jobs []JobNow, log []book.Event, needs func(JobNow) (book.Event, bool)) []book.Event {
	begins := !n.begun

	var tell []book.Event

	for _, e := range log[n.read:] {
		broke := n.justBroke(e)
		switch job.State(e.What) {
		case job.Asks, job.Stuck, job.Ready: // which the jobs below tell, for as long as it is so
			continue
		case job.Landed, job.Done, job.Dropped:
			if e.Again || n.forCoordinator {
				continue
			}
		case book.Broken:
			if !broke {
				continue
			}
		default:
			if !n.all {
				continue
			}
		}

		if !begins {
			tell = append(tell, n.told.markKnown(e))
		}
	}

	n.begun, n.read = true, len(log)
	if begins {
		tell = book.Ends(book.Since(log, n.since))
		for _, e := range n.broken {
			if !e.At.Before(n.since) {
				tell = append(tell, e)
			}
		}

		slices.Reverse(tell) // the ends come with the newest first
		slices.SortStableFunc(tell, func(a, b book.Event) int { return a.At.Compare(b.At) })
	}

	n.needing = map[string]bool{}

	for _, j := range jobs {
		e, certain := needs(j)
		n.needing[j.ID] = certain

		switch {
		case n.told.note(e, certain):
			tell = append(tell, n.told.markKnown(e))
		case begins && !certain && !j.Over():
			goesOn := book.EventOf(&j.Facts, string(job.Working), "")
			if j.State == job.Queued {
				goesOn = book.EventOf(&j.Facts, string(job.Queued), whyQueued(&j.Facts))
			}

			goesOn.At = time.Now()
			tell = append(tell, goesOn)
		}
	}

	if begins && n.forCoordinator {
		return nil
	}

	return tell
}

// markKnown says in an event that is about to be told how many of its reports were told before, and notes them all as
// told. A job's reports begin anew with other work, and then none of them was.
func (t told) markKnown(e book.Event) book.Event {
	if len(e.Reports) == 0 {
		return e
	}

	is := t[e.Job]
	for e.Known < min(len(is.reports), len(e.Reports)) && is.reports[e.Known] == e.Reports[e.Known] {
		e.Known++
	}

	is.reports = e.Reports
	t[e.Job] = is

	return e
}

// note records what a job needs, as [eye.needs] returned it, and returns whether that is news. A job that needs nothing
// for a while may need the same again.
func (t told) note(e book.Event, certain bool) bool {
	is := t[e.Job]
	was := is.topic

	switch {
	case certain:
		is.topic = topic(e)
	case e.What == "":
		is.topic = ""
	}

	t[e.Job] = is

	return certain && is.topic != was
}

// isTimeToTell is whether to wake the coordinator only to tell it how jobs ended: one that someone asked for did, and
// no other of those goes on by itself. needing is whether a job needs someone.
func isTimeToTell(unheard []book.Event, jobs []JobNow, needing map[string]bool) bool {
	all := map[string]job.Facts{}
	for _, j := range jobs {
		all[j.ID] = j.Facts
	}

	goesOn := func(j JobNow) bool {
		return j.Requested && j.GoesOn(all, func(id string) bool { return needing[id] })
	}

	return slices.ContainsFunc(unheard, func(e book.Event) bool { return e.Requested }) &&
		!slices.ContainsFunc(jobs, goesOn)
}

func newNews(since time.Time, all bool) *news {
	return &news{all: all, since: since, broken: map[string]book.Event{}, told: told{}}
}

// topic is what tells one need of a job from the next.
func topic(e book.Event) string {
	if e.What == string(job.Asks) {
		return e.What + " " + claude.Topic(e.Note) + strings.Join(e.Reports, " ")
	}

	return e.What + " " + e.Note + " " + strings.Join(e.Reports, " ")
}
