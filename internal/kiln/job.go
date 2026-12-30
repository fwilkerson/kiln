package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Accept lands the work of a job that is [job.Ready], and ends the job. The accept is for the change as it was when the
// job began to wait, also where the session first has to repair the work. It ends once the job comes to another state,
// or a person says more to the session. seen is the job as the developer saw it.
//
// A process of its own lands the work, so it lands also where Accept is cut off. Accept only waits for it, and says why
// the work did not land.
func (r *Repo) Accept(ctx context.Context, seen job.Facts) error {
	var was job.Facts

	err := r.book.Update(ctx, func(b *book.Book) error {
		now, err := b.Facts(seen.ID)
		if err != nil {
			return fmt.Errorf("%s is over, so there is nothing to accept", seen.ID)
		}

		if now.Started.Equal(seen.Started) && now.Accepted != nil && now.Landing() {
			return fmt.Errorf("%s was accepted already, and its work is landing", seen.ID)
		}

		kept, err := unchanged(b, seen)
		if err != nil {
			return err
		}

		err = kept.Accept()
		was = kept.Facts()

		return err
	})
	if err != nil {
		return err
	}

	var tried time.Time

	for ; ; time.Sleep(50 * time.Millisecond) {
		b, err := r.book.Read()
		if err != nil {
			return err
		}

		now, _ := b.Facts(was.ID)
		if over, err := arrived(now, &was); over || err != nil {
			if err == nil && now != nil {
				err = r.settle(ctx, was.ID)
			}

			return err
		}

		if time.Since(tried) > time.Second {
			tried = time.Now()

			if err := r.resume(ctx); err != nil {
				return err
			}
		}

		if ctx.Err() != nil {
			return fmt.Errorf("%s goes on landing without this: %w", was.ID, ctx.Err())
		}
	}
}

// Build starts a session on a spec. To build a spec is to approve it, so Build first commits what the main checkout
// holds of it. Where the spec has a job already, the session of that one hears that the spec changed. An effort in the
// order counts for it from the next time that its tab opens.
func (r *Repo) Build(ctx context.Context, spec string, o Order) (*job.Facts, error) {
	file := path.Join(settings.Specs, spec+".md")
	if err := git.ValidateName(spec); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	b, err := r.book.Read()
	if err != nil {
		return nil, err
	}

	j, _ := b.Facts(spec)
	o = o.forQueued(j)

	waits := j != nil && j.State == job.Queued || len(o.After) > 0
	if waits { // an order that is refused approves nothing
		if _, err := r.leftToWaitFor(ctx, b, spec, o.After); err != nil {
			return nil, err
		}
	}

	if err := r.approve(ctx, spec, file); err != nil {
		return nil, err
	}

	now, err := r.git.Version(ctx, git.Main, file)
	if err != nil {
		return nil, err
	}

	if now == "" {
		return nil, fmt.Errorf("neither main nor its checkout holds %s", file)
	}

	task := job.Task{ID: spec, From: spec, Spec: true, Source: file, Agent: "kiln:builder", Effort: o.Effort,
		Requested: true, Prompt: "Build the spec " + file + "."}

	if b, err = r.book.Read(); err != nil { // its turn may have come while the commit ran
		return nil, err
	}

	j, _ = b.Facts(spec)
	if waits && (j == nil || j.State == job.Queued) {
		return r.queue(ctx, task, o.After)
	}

	news := j != nil && isNews(j, file, now)
	// Where the job is over and the spec is unchanged, start refuses below, so the effort stays as it is.
	setsEffort := j != nil && o.Effort != "" && (news || !j.Over())

	if setsEffort { // before the session hears of the spec, since its tab may open for that
		err := r.book.Update(ctx, func(b *book.Book) error {
			kept, err := b.Job(spec)
			if err == nil {
				kept.TakeEffort(o.Effort)
				*j = kept.Facts()
			}

			return err
		})
		if err != nil {
			return nil, err
		}
	}

	if (waits || setsEffort) && !news {
		return j, nil
	}

	if news {
		tell, err := r.landing.Reread(ctx, spec, file)
		if err == nil {
			_, err = r.Say(ctx, spec, tell)
		}

		if err != nil {
			return j, fmt.Errorf("main holds the changed spec, and its session has not heard of it: %w", err)
		}

		return j, r.book.Update(ctx, func(b *book.Book) error {
			kept, err := b.Job(spec)
			if err == nil {
				kept.HasRead(file, now)
				*j = kept.Facts()
			}

			return err
		})
	}

	return r.start(ctx, task, true)
}

// Done records that the job's session found nothing to land, and why. Where that is not so, or where the session has
// not read the report that would go from main, the error is what it has to do first. It fails in any session but the
// job's own. Another that this one starts, such as to try its work, inherits KILN_JOB, and so calls Done with the
// same id.
func (r *Repo) Done(ctx context.Context, id, why string) error {
	j, err := r.book.Job(id)
	if err != nil {
		return err
	}

	if !j.IsOwn(r.env.get(claude.SessionID)) {
		return fmt.Errorf("only the job's own session can end %s, and this is another one. Nothing changed", id)
	}

	tell, err := r.landing.NothingToLand(ctx, id, why)
	if tell != "" {
		return errors.Join(errors.New(tell), err)
	}

	return err
}

// Drop closes a job's tab, and deletes its work. seen is the job as the developer saw it. A monitor then leaves what
// its check found alone, for as long as the check goes on finding it. The book says first that the job was dropped, so
// [Repo.Settle] finishes what a killed Drop began.
func (r *Repo) Drop(ctx context.Context, seen job.Facts) error {
	var was job.Facts

	err := r.book.Update(ctx, func(b *book.Book) error {
		j, err := unchanged(b, seen)
		if err != nil {
			return err
		}

		was = j.Facts()
		if j.Drop() {
			b.DropItem(was)
		}

		return nil
	})
	if err != nil {
		return err
	}

	if r.inOwnTab(&was) {
		return r.detach("drop", was.ID) // this process ends with that tab, and so before the work is gone
	}

	// Another kiln may have finished this meanwhile, and a later job may have the ID by now. Settle looks at both.
	return git.Patiently(ctx, func() error { return r.settle(ctx, was.ID) })
}

// Job returns a job as it is now.
func (r *Repo) Job(id string) (job.Facts, error) { return r.book.Job(id) }

// Land goes on with a landing, unless another kiln is at it. It is for a process of its own, which outlives the board
// and the terminal. What the session has to do goes to its tab, also where another kiln found that and was killed.
func (r *Repo) Land(ctx context.Context, id string) error {
	unlock, err := r.book.TryLock(ctx, book.Resuming(id))
	if err != nil || unlock == nil {
		return err
	}

	defer unlock() // once the session is told, or another kiln would tell it too

	tell, err := r.landing.Land(ctx, id)
	if err != nil {
		return err
	}

	if tell != "" {
		return r.tellSession(ctx, id, tell)
	}

	j, err := r.Job(id)
	if err == nil {
		err = r.startDue() // what waited for this landing
	}

	if err != nil || j.State == job.Working {
		return err
	}

	return r.detachFollow(&j)
}

// Settle ends each job that has been over for a minute: it closes the tab and deletes the worktree. A job whose
// worktree holds work after all waits for the developer, unless they dropped it. A landing that was cut off goes on.
// Once the last tab is closed, by whomever, the Rex session that kiln made for them goes too.
func (r *Repo) Settle(ctx context.Context) error {
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	var failed []error

	for _, j := range b.Jobs() {
		if j.Over() && time.Since(j.Changed) > lingerTime {
			failed = append(failed, r.settle(ctx, j.ID))
		}
	}

	failed = append(failed, r.resume(ctx))
	if b.Place != "" {
		// The board settles before each look, and must not wait here while a job opens.
		unlock, err := r.book.TryLock(ctx, book.MovingTabs())
		if err == nil && unlock != nil {
			err = r.vacate(ctx)

			unlock()
		}

		failed = append(failed, err)
	}

	return errors.Join(failed...)
}

// Source returns the spec or the bug's report that a job is for, as its session last read it.
func (r *Repo) Source(ctx context.Context, j job.Facts) (string, error) {
	version := j.Read[j.Source]
	if version == "" {
		return "", fmt.Errorf("main did not hold %s as the session of %s began", j.Source, j.ID)
	}

	return r.git.Text(ctx, version)
}

// StatusLine is what the developer's own status line last said in the session of a job, with its colors, or "".
func (r *Repo) StatusLine(id string) (string, error) { return r.book.StatusLine(id) }

// Tree is the job's worktree.
func (r *Repo) Tree(id string) string { return r.worktree(id).Dir }

// lingerTime is how long a landed job's tab stays open, for whoever is reading it. A job that is just starting has no
// tab for a moment either.
const lingerTime = time.Minute

// approve commits a spec as the main checkout holds it, unless main holds that.
func (r *Repo) approve(ctx context.Context, spec, file string) error {
	if _, err := os.Stat(filepath.Join(r.Top, file)); err != nil {
		return nil // main may hold it, while another branch is checked out
	}

	err := r.git.CommitFile(ctx, file, "docs("+spec+"): approve the spec")
	if errors.Is(err, git.ErrOffMain) {
		return fmt.Errorf("%s is not committed, and %s is not on main: commit the spec on main first", file, r.Top)
	}

	return err
}

// brief is what a session on a task goes by as main stands now: the Terms of the task, and the version of each spec and
// report. review is whether the work needs the project's reviews.
func (r *Repo) brief(ctx context.Context, task job.Task, review bool) (
	terms string, read map[string]string, err error) {
	c, err := r.configToWork(ctx)
	if err != nil {
		return "", nil, err
	}

	tip, err := r.git.MainTip(ctx)
	if err != nil {
		return "", nil, err
	}

	terms = howItLands(task)
	if review && len(c.Review) > 0 {
		terms += "\n\n" + askReviews(c, tip, task)
	}

	read, err = r.git.Versions(ctx, tip, settings.Specs, settings.Reports)

	return terms, read, err
}

// end closes a job's tab, deletes its worktree and its branch, and forgets the job.
func (r *Repo) end(ctx context.Context, id string) error {
	return git.Patiently(ctx, func() error {
		unlock, err := r.book.Lock(ctx, book.MovingTabs())
		if err != nil {
			return err
		}

		defer unlock()

		return r.endLocked(ctx, id)
	})
}

// endLocked is end for a caller that holds the lock for [book.MovingTabs]. It does not wait for another git, since the
// board settles before each look. A later try goes on from where this one stopped.
func (r *Repo) endLocked(ctx context.Context, id string) error {
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	j, err := b.Facts(id)
	if err != nil {
		return err
	}

	// The developer may accept a job in its own tab. This process ends with that tab, so it closes last.
	own := r.inOwnTab(j)
	if j.Block != "" && !own {
		if err := r.rex.Close(ctx, j.Block); err != nil {
			return err
		}
	}

	if err := r.worktree(id).Remove(ctx); err != nil {
		return err
	}

	if err := r.git.Forget(ctx, job.Branch(id)); err != nil {
		return err
	}

	if err := r.landing.Forget(ctx, id); err != nil {
		return err
	}

	if err := r.book.RemoveFiles(id); err != nil {
		return err
	}

	if err := r.book.Update(ctx, func(b *book.Book) error { b.Remove(id); return nil }); err != nil {
		return err
	}

	if !own {
		return r.vacate(ctx)
	}

	// What is left to do once this tab is closed takes a process that outlives it.
	return errors.Join(r.detachFollow(j), r.rex.Close(ctx, j.Block))
}

// openFirstTab opens the first tab of a job that just began. Before that, it clears the status line that an earlier job
// of that name may have left.
func (r *Repo) openFirstTab(ctx context.Context, j *job.Facts) error {
	// The session of an earlier job of that name may have told its status line while kiln ended that job.
	if err := r.book.KeepStatusLine(j.ID, nil); err != nil {
		return err
	}

	return r.open(ctx, j, "")
}

// resume has each landing go on that no kiln is at, such as where one was killed, has each session hear what a killed
// kiln left unsaid, and has each job start whose turn has come. A process of its own does that. A session that asks
// something would take kiln's words for the answer, so it hears them later. So does each while Rex does not answer.
func (r *Repo) resume(ctx context.Context) error {
	cutOff, err := r.landing.CutOff()
	failed := []error{err, r.startDue()}

	speaks := func(j job.Facts) bool { return !j.Landing() }
	if slices.ContainsFunc(cutOff, speaks) {
		programs, err := r.rex.All(ctx)
		failed = append(failed, err)

		cutOff = slices.DeleteFunc(cutOff, func(j job.Facts) bool {
			asks := func(p rex.Program) bool { return p.Block == j.Block && p.State == rex.Blocked }
			return speaks(j) && (err != nil || slices.ContainsFunc(programs, asks))
		})
	}

	for _, j := range cutOff {
		busy, err := r.book.Held(book.Resuming(j.ID))
		if err == nil && !busy {
			err = r.detach("land", j.ID)
		}

		failed = append(failed, err)
	}

	return errors.Join(failed...)
}

// settle ends a job that is over, unless its worktree holds work that the developer did not drop.
func (r *Repo) settle(ctx context.Context, id string) error {
	unlock, err := r.book.Lock(ctx, book.MovingTabs())
	if err != nil {
		return err
	}

	defer unlock()

	// Another kiln may have settled the job meanwhile, or the developer gave its session more to do.
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	j, _ := b.Facts(id)
	if j == nil || !j.Over() {
		return nil
	}

	if j.State != job.Dropped && r.worktree(id).Exists() {
		left, err := r.landing.HasWork(ctx, id)
		if err != nil {
			return err
		}

		if left {
			return r.book.Update(ctx, func(b *book.Book) error {
				if j, _ := b.Job(id); j != nil {
					j.LeftWork("it is over, and its worktree still holds work that main lacks. Tell its session " +
						"to finish that, or drop the job")
				}

				return nil
			})
		}
	}

	return r.endLocked(ctx, id)
}

// start enters a job in the book, and opens its tab. A job that cannot open leaves nothing behind.
func (r *Repo) start(ctx context.Context, task job.Task, review bool) (*job.Facts, error) {
	terms, read, err := r.brief(ctx, task, review)
	if err != nil {
		return nil, err
	}

	task.Terms = terms

	var j *job.Facts

	err = r.book.Update(ctx, func(b *book.Book) error {
		if there, _ := b.Facts(task.ID); there != nil {
			return fmt.Errorf("%s has a job already, which is %s: drop it, or tell its session what you want",
				task.ID, there.State)
		}

		b.Add(job.New(task, read))
		j, err = b.Facts(task.ID)

		return err
	})
	if err != nil {
		return nil, err
	}

	if err := r.openFirstTab(ctx, j); err != nil {
		return nil, errors.Join(err, r.end(context.WithoutCancel(ctx), task.ID))
	}

	return j, nil
}

// worktree is what git does in a job's worktree, or in a checkout of kiln's own that has an ID like one.
func (r *Repo) worktree(id string) git.Worktree { return r.git.Worktree(job.Worktree(id)) }

// arrived is whether a job that the developer accepted has landed. now is the job at the moment, or nil. The error says
// why its work did not land.
func arrived(now, was *job.Facts) (bool, error) {
	switch {
	case now == nil || !now.Started.Equal(was.Started) || now.State == job.Landed || now.Landed != was.Landed:
		return true, nil
	case now.LandsNow(was.Lands) || now.Unsaid != nil:
		return false, nil
	case now.State != job.Working:
		return false, errors.New(cmp.Or(now.Note, fmt.Sprintf("%s did not land, and is %s now", now.ID, now.State)))
	case now.Accepted == nil:
		return false, errors.New(job.SaidMore)
	}

	return false, fmt.Errorf("the work no longer passes, so its session was told to see to it: %s", now.Note)
}

// unchanged returns a job, or an error where it is no longer as the developer saw it. A later job may have the same ID.
func unchanged(b *book.Book, seen job.Facts) (*job.Job, error) {
	j, err := b.Job(seen.ID)
	if err != nil {
		return nil, err
	}

	if is := j.Facts(); !is.Started.Equal(seen.Started) || !is.Changed.Equal(seen.Changed) {
		return nil, fmt.Errorf("nothing was done, since %s changed, and is %s by now: look again", is.ID, is.State)
	}

	return j, nil
}
