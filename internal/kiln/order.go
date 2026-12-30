package kiln

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Order says how to run one job: after which others, and at which effort.
type Order struct {
	// After names jobs that have to land first. The session starts by itself then, on what main holds by that time.
	// For a job that waits already, they take the place of what it waited for. With none, it starts at once, unless the
	// order has an Effort.
	After []string
	// Effort is how hard the session of this one job thinks, in a word that Claude Code takes, such as high. With "",
	// a job that kiln has already keeps its own, and a new one takes that of its agent.
	Effort string
}

// StartQueued starts the session of a job whose turn has come, on what main holds by now. Nobody may be there, so it
// tries again for some minutes where that fails, as Rex does while a laptop wakes. A job that cannot start then waits
// for someone. It is for a process of its own, as [Repo.Land] is.
func (r *Repo) StartQueued(ctx context.Context, id string) error { return r.startQueued(ctx, id, 10) }

// errWithdrawn says that main lacks what a job is for, so that no further try can start it.
var errWithdrawn = errors.New("main no longer holds")

// forQueued is the order for a job that may wait already. One with only an effort leaves alone what the job waits for,
// or the job would start before the work that it needs is there. One that is held up starts, as the board says.
func (o Order) forQueued(j *job.Facts) Order {
	if j == nil || j.State != job.Queued || j.IsHeldUp() || o.Effort == "" || len(o.After) > 0 {
		return o
	}

	for _, a := range j.After {
		o.After = append(o.After, a.ID)
	}

	return o
}

// begin notes in the book that a job whose turn has come is at work, with its Terms and the specs and reports as main
// has them now, and updates j to match. The caller then opens its tab. began is false where another kiln was faster.
func (r *Repo) begin(ctx context.Context, j *job.Facts) (began bool, err error) {
	review := j.Spec
	if !j.Spec {
		m, err := settings.ReadMonitor(ctx, r.git, j.From)
		if err != nil {
			return false, err
		}

		review = m.Review
	}

	terms, read, err := r.brief(ctx, j.Task, review)
	if err != nil {
		return false, err
	}

	if j.Source != "" && read[j.Source] == "" {
		return false, fmt.Errorf("%w %s", errWithdrawn, j.Source)
	}

	err = r.book.Update(ctx, func(b *book.Book) error {
		kept, err := b.Job(j.ID)
		if err == nil {
			began = kept.Begin(terms, read)
			*j = kept.Facts()
		}

		return err
	})

	return began, err
}

// hasSpec is whether main or its checkout holds a spec.
func (r *Repo) hasSpec(ctx context.Context, name string) bool {
	_, missing := os.Stat(filepath.Join(r.Top, settings.Specs, name+".md"))
	_, lacks := r.Spec(ctx, name)

	return missing == nil || lacks == nil
}

// leftToWaitFor picks the jobs that have yet to land from those that a job is to wait for. It is an error where the job
// has a session already, or where one of the others never lands, since no job has that name, it ended otherwise, or it
// waits for this job itself.
func (r *Repo) leftToWaitFor(ctx context.Context, b *book.Book, id string, after []string) (left []string, err error) {
	log, err := r.book.Log()
	if err != nil {
		return nil, err
	}

	if j, _ := b.Facts(id); j != nil && j.State != job.Queued {
		return nil, fmt.Errorf("%s has a job already, which is %s: only one whose session has not started can wait "+
			"for another", id, j.State)
	}

	for _, other := range after {
		if circle := pathTo(b, other, id); circle != nil {
			return nil, fmt.Errorf("the order goes round in a circle: %s would wait for %s", id,
				strings.Join(circle, ", which waits for "))
		}

		ended := ""

		j, unknown := b.Facts(other)
		if j == nil {
			end, ok := book.End(log, other, time.Time{})
			if !ok || r.hasSpec(ctx, other) { // a spec with no job is new, whatever landed by that name before
				return nil, unknown
			}

			ended = end.What
		} else if j.Landed != "" { // also where someone told its session more since
			ended = string(job.Landed)
		} else if j.Over() {
			ended = string(j.State)
		}

		switch {
		case ended == string(job.Landed) || slices.Contains(left, other):
		case ended != "":
			return nil, fmt.Errorf("%s waits for no landing of %s, since that %s", id, other, howEnded(ended))
		default:
			left = append(left, other)
		}
	}

	return left, nil
}

// queue has a job wait until each of some others landed, whether kiln has the job already or not. Where none is left to
// wait for, the job starts at once.
func (r *Repo) queue(ctx context.Context, task job.Task, after []string) (*job.Facts, error) {
	if _, err := r.configToWork(ctx); err != nil {
		return nil, err
	}

	var j job.Facts

	err := r.book.Update(ctx, func(b *book.Book) error {
		left, err := r.leftToWaitFor(ctx, b, task.ID, after)
		if err != nil {
			return err
		}

		kept, _ := b.Job(task.ID)
		if kept == nil {
			kept = job.NewQueued(task, left)
			b.Add(kept)
		} else {
			kept.TakePrompt(task.Prompt)
			kept.TakeEffort(task.Effort)
			kept.WaitFor(left)
		}

		j = kept.Facts()

		return nil
	})
	if err != nil || !j.IsDue() {
		return &j, err
	}

	if err := r.startQueued(ctx, j.ID, 1); err != nil {
		return nil, err
	}

	j, err = r.Job(j.ID)

	return &j, err
}

// startDue starts each job whose turn has come, in a process of its own. Where two do so at once, one of them starts
// the session.
func (r *Repo) startDue() error {
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	var failed []error

	for _, j := range b.Jobs() {
		if j.IsDue() {
			failed = append(failed, r.detach("start", j.ID))
		}
	}

	return errors.Join(failed...)
}

// startQueued is [Repo.StartQueued] with so many tries. Where another kiln is at it, that one goes on.
func (r *Repo) startQueued(ctx context.Context, id string, tries int) error {
	unlock, err := r.book.TryLock(ctx, book.Resuming(id))
	if err != nil || unlock == nil {
		return err
	}

	defer unlock()

	began := false

	for wait := time.Second; ; wait = min(2*wait, time.Minute) {
		j, err := r.Job(id)
		if err != nil {
			return err
		}

		if !began {
			if !j.IsDue() {
				return notDue(&j)
			}

			began, err = r.begin(ctx, &j)
		}

		if err == nil && began {
			err = r.openFirstTab(ctx, &j)
		}

		if err == nil || errors.Is(err, job.ErrDropped) {
			return err
		}

		if tries--; tries <= 0 || errors.Is(err, errWithdrawn) || ctx.Err() != nil {
			return errors.Join(err, r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
				if j, _ := b.Job(id); j != nil {
					j.CouldNotStart(plain.ErrorNote("its session could not start", err))
				}

				return nil
			}))
		}

		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// howEnded says how a job ended that did not land.
func howEnded(what string) string {
	switch what {
	case string(job.Done):
		return "ended with nothing to land"
	case job.Gone:
		return "could not start"
	}

	return "was dropped"
}

// notDue says why a job has no session that could start or hear something now.
func notDue(j *job.Facts) error {
	if j.State != job.Queued {
		return fmt.Errorf("%s has a session already, and is %s", j.ID, j.State)
	}

	return fmt.Errorf("%s has no session yet: %s", j.ID, whyQueued(j))
}

// pathTo is the way from a job to another along what each waits for, with both of them in it, or nil where none leads
// there.
func pathTo(b *book.Book, from, to string) []string {
	if from == to {
		return []string{to}
	}

	j, _ := b.Facts(from)
	if j == nil {
		return nil
	}

	for _, a := range j.After {
		if path := pathTo(b, a.ID, to); path != nil {
			return append([]string{from}, path...)
		}
	}

	return nil
}

// whyQueued says why a [job.Queued] job has not started: what it waits for, or that its session is about to start.
// Where it does not start by itself, that is Markdown on why, and on what someone can do about it.
func whyQueued(j *job.Facts) string {
	var waits, ended []string

	for _, a := range j.After {
		if a.Ended == "" {
			waits = append(waits, a.ID)
		} else {
			ended = append(ended, a.ID+" "+howEnded(a.Ended))
		}
	}

	if !j.IsHeldUp() {
		if len(waits) == 0 {
			return "its session is about to start"
		}

		return "waits for " + strings.Join(waits, " and ") + " to land"
	}

	again := "kiln build " + j.ID
	if !j.Spec {
		again = "kiln run " + j.From + " '" + strings.ReplaceAll(j.Item, "'", `'\''`) + "'"
	}

	why := j.Note
	if why == "" {
		why = strings.Join(ended, ", and ") + ", so what it waits for does not land."
	}

	return why + "\n\n" + plain.CodeSpan(again) + " starts it now, and with " + plain.CodeSpan("--after") +
		" and a name it waits for that job. " + plain.CodeSpan("kiln drop "+j.ID) + " drops it."
}
