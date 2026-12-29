// Package landing is the way of a job's work to main, from the end of its session's turn. [Way.EndTurn] goes all of it.
// Main moves only once each of these holds, in this order:
//
//	committed   all of the work is committed, on the job's branch
//	reviewed    the session has the findings of each review that the project names, on all that it was asked for
//	read        it has read the spec and the reports that go from main with the work, as main holds them now
//	merged      the work stands on main as it is now, with no conflict
//	passed      the project's gate passes there, in a checkout of kiln's own, and leaves no change behind. The check
//	            of the job's monitor no longer finds what the job is for
//	seen        the developer accepted what they want to see of it, or there is no such thing
//
// Then main takes the very commit that passed. Where main moved meanwhile, all from read on has to hold once more. No
// word of a session counts for any of this. What the session can mend, it is told. All else waits for the developer.
//
// Two commits get to main without a gate, and each deletes one file, in the version that the session read: a report
// that needs no fix, by [Way.NothingToLand], and the spec of a build that the developer merged themselves.
//
// The other methods of [Way], by when one has a use for them:
//
//	the session works      Told, ReviewBegins and RanSkill note what counts for its reviews, and TooEarly keeps those
//	                       from missing work. Reread is what it is told where a spec changed
//	after a kill           CutOff names the jobs that a killed kiln left on the way, and Land goes on with one
//	after an accept        Land lands the work
//	someone looks at it    Diff is what the work changes, and DiffOnMain what it changed once it landed
//	the job ends           HasWork is whether main lacks some of its work, and Forget lets go of what git keeps
//
// From read on, all goes by the session's last commit. The checkout where that has to pass is .kiln/work/.gate, and it
// stays from one gate to the next, for what tools keep there.
//
// The package reads the session's worktree, and changes nothing there. It speaks to no session, opens no tab, and
// starts nothing that outlives the call. Its methods return what the session has to do, and internal/kiln tells it.
package landing

import (
	"context"
	"errors"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Way is the way to main in one repository.
type Way struct {
	git  *git.Repo
	book *book.Store
}

// New is the way to main of a repository, for the jobs in a book.
func New(repo *git.Repo, jobs *book.Store) *Way { return &Way{git: repo, book: jobs} }

// CutOff is each job whose landing no kiln is at, or whose session has yet to hear why its work was refused, though the
// kiln that refused it had the time to say so. [Way.Land] goes on with it. This starts no process, since the board asks
// at each look.
func (w *Way) CutOff() ([]job.Facts, error) {
	b, err := w.book.Read()
	if err != nil {
		return nil, err
	}

	var (
		cutOff []job.Facts
		failed []error
	)

	for _, j := range b.Jobs() {
		if !j.Landing() && !leftUnsaid(&j) {
			continue
		}

		busy, err := w.book.Held(book.Landing(j.ID))
		if err == nil && !busy {
			cutOff = append(cutOff, j)
		}

		failed = append(failed, err)
	}

	return cutOff, errors.Join(failed...)
}

// EndTurn lands the work of a job whose session ended its turn with the words said, as far as it gets. tell is what the
// session must do next, or "" where its turn may end. The caller tells the session, and then the job that it
// [job.Job.Heard].
func (w *Way) EndTurn(ctx context.Context, id, said string) (tell string, err error) {
	if _, err := settings.ReadConfig(ctx, w.git); err != nil {
		return "", err
	}

	// What the developer accepted lands first, and what the session did since is judged on top of it.
	unlock, err := w.book.Lock(ctx, book.EndingTurn(id))
	if err != nil {
		return "", err
	}

	defer unlock()

	if tell, err := w.finishLanding(ctx, id); err != nil || tell != "" {
		return tell, err
	}

	b, err := w.book.Read()
	if err != nil {
		return "", err
	}

	j, err := b.Facts(id)
	if err != nil {
		return "", err
	}

	if j.State == job.Dropped {
		return "", nil
	}

	if j.Over() {
		// The job stays over, unless its session has work to land after all. Words to the session put it back to work.
		left, ahead, err := w.unlanded(ctx, j)
		if err != nil {
			return "", err
		}

		if left+ahead == "" {
			return "", w.book.Update(ctx, func(b *book.Book) error {
				if j, _ := b.Job(id); j != nil {
					j.StaysOver(said)
				}

				return nil
			})
		}
	}

	var (
		work string
		v    job.Verdict
	)
	if err = w.noteFoundVersions(ctx, j); err == nil {
		work, v, err = w.judge(ctx, j)
	}

	if err != nil {
		v = job.Verdict{Note: plain.ErrorNote("kiln could not go on with its work", err)}
	}

	if err != nil || work == "" {
		head, err := w.worktree(id).Head(ctx)
		if err != nil {
			return "", err
		}

		v.Said = said

		return w.decide(ctx, id, v, head, j.Prompts, false)
	}

	err = w.book.Update(ctx, func(b *book.Book) error {
		kept, err := b.Job(id)
		if err == nil {
			kept.TurnEnded(work, said, j.Prompts)
		}

		return err
	})
	if err != nil {
		return "", err
	}

	return w.finishLanding(ctx, id)
}

// Forget lets go of what git keeps for the landing of a job that ends.
func (w *Way) Forget(ctx context.Context, id string) error {
	return w.git.Forget(ctx, passedRef(id), settledRef(id))
}

// HasWork is whether a job's worktree or branch holds work that main lacks, which would go with them.
func (w *Way) HasWork(ctx context.Context, id string) (bool, error) {
	j, err := w.book.Job(id)
	if err != nil {
		return false, err
	}

	left, ahead, err := w.unlanded(ctx, &j)

	return left+ahead != "", err
}

// Land goes on with a landing, unless another kiln is at it. tell is what the session has to do, as from [Way.EndTurn],
// also where another kiln found that and was killed before it told the session. Until the job has [job.Job.Heard],
// each call returns that anew. So the caller sees to it that no other does the same meanwhile.
func (w *Way) Land(ctx context.Context, id string) (tell string, err error) {
	unlock, err := w.book.TryLock(ctx, book.Landing(id))
	if err != nil || unlock == nil {
		return "", err
	}

	defer unlock()

	if tell, err := w.finishLanding(ctx, id); err != nil || tell != "" {
		return tell, err
	}

	j, err := w.book.Job(id)
	if err != nil || !leftUnsaid(&j) {
		return "", err
	}

	return j.Unsaid.Tell, nil
}

// NothingToLand ends a job whose session found nothing to land, and says why. A report that needs no fix goes from
// main. The monitor leaves alone what its check found, or it would start a session on that at each look. tell is what
// the session has to do first, or "": it has work to land after all, or has not read what main holds of the report.
func (w *Way) NothingToLand(ctx context.Context, id, why string) (tell string, err error) {
	j, err := w.book.Job(id)
	if err != nil {
		return "", err
	}

	if j.State == job.Dropped {
		return "", job.ErrDropped
	}

	if left, ahead, err := w.unlanded(ctx, &j); err != nil {
		return "", err
	} else if left+ahead != "" || j.Landing() {
		return hasWorkToLand, nil
	}

	if j.Source != "" && !j.Spec {
		if tell, err := w.deleteReport(ctx, &j, why); err != nil || tell != "" {
			return tell, err
		}
	}

	err = w.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err != nil {
			return err
		}

		if !j.NothingToLand(why) {
			tell = hasWorkToLand
			return nil
		}

		b.DropItem(j.Facts())

		return nil
	})

	return tell, err
}

// tellTime is how long a kiln may take to tell a session why its work was refused.
const tellTime = time.Minute

// hasWorkToLand is the answer to a session that says there is nothing to land, while there is.
const hasWorkToLand = "this worktree holds work to land. Commit it, and end your turn"

// worktree is what git does in a job's worktree, or in a checkout of kiln's own.
func (w *Way) worktree(id string) git.Worktree { return w.git.Worktree(job.Worktree(id)) }

// leftUnsaid is whether a session has yet to hear why its work was refused, though the kiln that refused it had the
// time to say so. That one holds no lock as it does.
func leftUnsaid(j *job.Facts) bool { return j.Unsaid != nil && time.Since(j.Changed) > tellTime }
