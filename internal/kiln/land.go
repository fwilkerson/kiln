package kiln

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
)

// gateID names the checkout in which kiln has work pass, as an ID names the worktree of a job. Only the kiln that holds
// the lock for [book.MovingMain] works there. It stays from one gate to the next, with the files that git ignores.
const gateID = ".gate"

// gateTime bounds one run of the gate.
const gateTime = time.Hour

// errEnded is why kiln stops on the way to main: the developer said more to the session, or dropped the job.
var errEnded = errors.New("the work is no longer on its way to main")

// errMoved is why work has to pass once more: main moved while it did.
var errMoved = errors.New("main moved")

// Land goes on with a landing, unless another kiln is at it. It is for a process of its own, which outlives the board
// and the terminal. What the session has to do goes to its tab, also where another kiln found that and was killed.
func (r *Repo) Land(ctx context.Context, id string) error {
	unlock, err := r.book.TryLock(ctx, book.Landing(id))
	if err != nil || unlock == nil {
		return err
	}

	defer unlock()

	tell, err := r.bring(ctx, id)
	if err != nil {
		return err
	}

	j, err := r.Job(id)
	if err != nil {
		return err
	}

	if tell == "" && leftUnsaid(&j) {
		tell = j.Unsaid.Tell
	}

	if tell != "" {
		return r.demand(ctx, id, tell)
	}

	if j.State == job.Working {
		return nil
	}

	return r.soon(&j)
}

// bring takes the work in a job's Lands to main, if there is any, or finds what keeps it from there. It goes by the
// book, so it goes on where a kiln was killed. It returns what the session has to do, or "". The caller holds the lock
// for [book.Landing].
func (r *Repo) bring(ctx context.Context, id string) (tell string, err error) {
	j, err := r.Job(id)
	if err != nil || !j.Landing() {
		return "", err
	}

	work, said := j.Lands, j.Said

	during, stop := context.WithCancel(ctx)
	defer stop()

	go func() {
		// The gate may take an hour, and nobody waits for it once the developer said more.
		for during.Err() == nil {
			if now, err := r.book.Read(); err == nil {
				if j, _ := now.Facts(id); j == nil || !j.LandsNow(work) {
					stop()
				}
			}

			select {
			case <-during.Done():
			case <-time.After(300 * time.Millisecond):
			}
		}
	}()

	v, err := r.land(during, &j)
	switch {
	case ctx.Err() != nil && v.Landed == "":
		return "", ctx.Err() // the job's Lands stays, and another kiln goes on
	case errors.Is(err, errEnded), during.Err() != nil && v.Landed == "":
		return "", nil
	case err != nil:
		v = job.Verdict{Note: plain.Quoted("kiln could not go on with its work", err)}
	default:
		v.Said = said
	}

	return r.decide(context.WithoutCancel(ctx), id, v, work, j.Prompts, true)
}

// discardBuilt has a spec go from main whose build the developer merged themselves, unless the spec changed since. v is
// the verdict on that merge. The caller holds the lock for [book.MovingMain].
func (r *Repo) discardBuilt(ctx context.Context, j *job.Facts, v job.Verdict) (job.Verdict, error) {
	var is []string

	for _, commit := range []string{git.Main, j.Base, j.Work} {
		version, err := r.git.Version(ctx, commit, j.Source)
		if err != nil {
			return job.Verdict{}, err
		}

		is = append(is, version)
	}

	if is[0] == "" || !slices.Contains(is[1:], is[0]) {
		return v, nil
	}

	_, err := r.discard(ctx, j, is[0], "docs: delete what is done")
	if errors.Is(err, errUnread) {
		return v, nil
	}

	if err != nil {
		return job.Verdict{}, err
	}

	merge := v.Landed
	if v.Landed, err = r.git.MainTip(ctx); err == nil && v.Landed != merge {
		v.Commits = append(v.Commits, v.Landed)
	}

	return v, err
}

// gate runs the project's commands in kiln's checkout. It returns what the first one to fail printed, or "".
func (r *Repo) gate(ctx context.Context, c settings.Config, j *job.Facts) (failure string, err error) {
	ctx, cancel := context.WithTimeout(ctx, gateTime)
	defer cancel()

	start, what := time.Now(), book.Passed

	for _, command := range c.Gate {
		var out bytes.Buffer

		err := shell.Run(ctx, r.Tree(gateID), command, &out, &out)
		if errors.Is(err, context.Canceled) {
			return "", err
		}

		if err != nil {
			what = job.Refused

			failure = fmt.Sprintf("The gate failed: %s, %v.", plain.Span(command), err)

			log, err := r.book.KeepOutput(j.ID, out.Bytes())
			if err != nil {
				return "", err
			}

			failure += fmt.Sprintf(" All it printed is in %s. The end of it:\n\n%s", plain.Span(log),
				plain.Tail(out.String(), 80))

			break
		}
	}

	return failure, r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		e := book.EventOf(j, what, "")
		e.Seconds = time.Since(start).Seconds()
		b.Log(e)

		return nil
	})
}

// hasChangedSince is whether a session's work up to a commit differs from its work up to an earlier one, in more than
// specs and reports. It does not where the session only put that on a newer main.
func (r *Repo) hasChangedSince(ctx context.Context, work, earlier string) (bool, error) {
	if work == earlier {
		return false, nil
	}

	fork, err := r.git.Fork(ctx, work, git.Main)
	if err != nil {
		return false, err
	}

	// A file in which the two conflict holds git's marks in that tree, so it differs from what the session made of it.
	tree, _, err := r.git.Merge(ctx, "", earlier, fork)
	if err != nil {
		return false, err
	}

	return r.differs(ctx, tree, work)
}

// land takes the work in a job's Lands as far towards main as it gets, one job at a time.
func (r *Repo) land(ctx context.Context, j *job.Facts) (job.Verdict, error) {
	unlock, err := r.book.Lock(ctx, book.MovingMain(j.ID))
	if err != nil {
		return job.Verdict{}, err
	}

	defer unlock()

	// The developer may commit to main while the work passes, and then it has to pass once more.
	for {
		if v, err := r.try(ctx, j); !errors.Is(err, errMoved) {
			return v, err
		}
	}
}

// landed is the verdict on a job's work that came to main as it passed.
func (r *Repo) landed(ctx context.Context, j *job.Facts) (v job.Verdict, err error) {
	v = job.Verdict{Landed: j.Passed, Took: j.Work, Root: r.root(ctx, j, j.Work, j.Base)}
	if v.Commits, err = r.git.Commits(ctx, j.Base, j.Passed); err == nil {
		v.Settled, err = r.settledBy(ctx, j, j.Passed)
	}

	return v, err
}

// merged is the verdict on a job's work that passed, and that the developer merged themselves.
func (r *Repo) merged(ctx context.Context, j *job.Facts) (v job.Verdict, err error) {
	v = job.Verdict{Took: j.Work, Root: r.root(ctx, j, j.Work, j.Base)}
	if v.Landed, err = r.git.MainTip(ctx); err != nil {
		return job.Verdict{}, err
	}

	if v.Commits, err = r.git.Commits(ctx, j.Base, j.Work); err == nil {
		v.Settled, err = r.settledBy(ctx, j, j.Work)
	}

	return v, err
}

// move has main take the commit head. It does not where main holds a commit that head lacks. refused says why main
// cannot move, such as for a change in its checkout that is not committed.
func (r *Repo) move(ctx context.Context, head string) (moved bool, refused string, err error) {
	moved, why, err := r.git.MoveMain(ctx, head)
	if why != nil {
		refused = plain.Quoted("Its work passed, and cannot land in "+plain.Span(why.Dir), why.Why)
	}

	return moved, refused, err
}

// news is whether main lacks some of the work up to a commit of the session. Once some of it landed, that is where the
// session changed something since. Its own commits are then still not the ones that main got.
func (r *Repo) news(ctx context.Context, j *job.Facts, work string) (bool, error) {
	if j.Took == "" {
		ahead, err := r.git.Commits(ctx, git.Main, work)
		return len(ahead) > 0, err
	}

	if work == j.Took {
		return false, nil
	}

	from, err := r.since(ctx, j, work, git.Main)
	if err != nil {
		return false, err
	}

	same, err := r.git.SameFiles(ctx, from, work)

	return err == nil && !same, err
}

// noteUnrecordedLanding notes work of a job that is on main already, as [Repo.unrecorded] finds it. The session has
// work after that by now, since a person told it more.
func (r *Repo) noteUnrecordedLanding(ctx context.Context, j *job.Facts) error {
	if j.Work == j.Took {
		return nil
	}

	v, err := r.unrecorded(ctx, j)
	if err != nil || v.Landed == "" {
		return err
	}

	return r.book.Update(ctx, func(b *book.Book) error {
		is, _ := b.Job(j.ID)
		if is == nil || !is.WasOnMain(v.OnMain, j.Lands) {
			return errEnded
		}

		*j = is.Facts()

		return nil
	})
}

// pass runs the gate and the monitor's check in kiln's checkout, which holds the work. It returns what the session has
// to do, or "".
func (r *Repo) pass(ctx context.Context, c settings.Config, m settings.Monitor, j *job.Facts) (tell string, err error) {
	failure, err := r.gate(ctx, c, j)
	if err != nil {
		return "", err
	}

	if left, err := r.worktree(gateID).Uncommitted(ctx); err != nil {
		return "", err
	} else if failure == "" && left != "" {
		failure = "The gate passed, and left changes that are not committed. Main would lack them. Commit those that " +
			"belong to your work, and have git ignore the rest.\n\n" + left
	}

	if failure == "" && m.Check != "" && m.Recheck {
		failure = r.recheck(ctx, j, m)
	}

	if err := ctx.Err(); err != nil {
		return "", err // which may be all that failed
	}

	if failure != "" {
		failure += "\n\nThis ran in a clean checkout of kiln's own, where your commits stand on main. It lacks the " +
			"files that git ignores in your worktree. See to it in your worktree, commit, and finish again."
	}

	return failure, nil
}

// rebase is the command by which a session puts its work on main. What landed of it already stays out of that.
func (r *Repo) rebase(ctx context.Context, j *job.Facts, work string) string {
	if j.Took != "" && r.git.Within(ctx, j.Took, work) && !r.git.Within(ctx, j.Landed, work) {
		return fmt.Sprintf("git rebase --onto main %.12s", j.Took)
	}

	return "git rebase main"
}

// resume has each landing go on that no kiln is at, such as where one was killed, and has each session hear what a
// killed kiln left unsaid. A process of its own does that. A session that asks something would take kiln's words for
// the answer, so it hears them later. So does each while Rex does not answer.
func (r *Repo) resume(ctx context.Context, b *book.Book) error {
	var failed []error

	jobs := b.Jobs()
	asks := map[string]bool{}

	unheard := slices.ContainsFunc(jobs, func(j job.Facts) bool { return leftUnsaid(&j) })
	if unheard {
		programs, err := r.rex.All(ctx)
		for _, p := range programs {
			asks[p.Block] = p.State == rex.Blocked
		}

		unheard = err == nil
		failed = append(failed, err)
	}

	for _, j := range jobs {
		if !j.Landing() && (!unheard || !leftUnsaid(&j) || asks[j.Block]) {
			continue
		}

		if busy, err := r.book.Held(book.Landing(j.ID)); err != nil || busy {
			failed = append(failed, err)
			continue
		}

		failed = append(failed, r.detach("land", j.ID))
	}

	return errors.Join(failed...)
}

// rewrites is whether a session changed the commits themselves of which some landed, as by git commit --amend. It did
// not where it started anew from an older main, and what landed must then stay there.
func (r *Repo) rewrites(ctx context.Context, j *job.Facts, work string) (bool, error) {
	if !r.git.Within(ctx, j.Root, work) {
		return false, nil
	}

	if work != j.Root && r.git.Within(ctx, work, j.Took) {
		return true, nil // it dropped the last of them
	}

	fork, err := r.git.Fork(ctx, j.Took, work)
	if err != nil {
		return false, err
	}

	if !r.git.Within(ctx, fork, git.Main) {
		return true, nil // it still stands on a commit of its own that landed in another form
	}

	was, err := r.git.Authorship(ctx, fork, j.Took)
	if err != nil {
		return false, err
	}

	is, err := r.git.Authorship(ctx, fork, work)
	if err != nil {
		return false, err
	}

	if slices.ContainsFunc(is, func(who string) bool { return slices.Contains(was, who) }) {
		return true, nil
	}

	// All of it may be in a new commit. That holds some file as it landed.
	landed, err := r.git.Changed(ctx, fork, j.Took)
	if err != nil {
		return false, err
	}

	differs, err := r.git.Changed(ctx, j.Took, work)

	return slices.ContainsFunc(landed, func(file string) bool { return !slices.Contains(differs, file) }), err
}

// root is the job's Root once its work up to a commit landed on base. What the session adds to work that landed stands
// where that did, though main may have got the very commits of it.
func (r *Repo) root(ctx context.Context, j *job.Facts, work, base string) string {
	fork, err := r.git.Fork(ctx, work, base)
	if err != nil || j.Took != "" && r.git.Within(ctx, fork, j.Took) {
		return j.Root
	}

	return fork
}

// settled names the files that go from main with a job's work: each report that the session deleted, and the spec that
// it built. from is what the work started from.
func (r *Repo) settled(ctx context.Context, j *job.Facts, from, work string) ([]string, error) {
	files, err := r.git.Deleted(ctx, from, work, settings.Reports)
	if j.Spec {
		files = append(files, j.Source)
	}

	return files, err
}

// settledBy is the job's Settled once main got its work up to a commit. It is "" where that work took no
// Source from main, or where main holds one now.
func (r *Repo) settledBy(ctx context.Context, j *job.Facts, work string) (string, error) {
	if j.Source == "" {
		return "", nil
	}

	for commit, holds := range map[string]bool{j.Base: true, work: false, git.Main: false} {
		if version, err := r.git.Version(ctx, commit, j.Source); err != nil || (version != "") != holds {
			return "", err
		}
	}

	return r.git.Removal(ctx, git.Main, j.Source)
}

// since is what a session's work up to a commit started from, as a commit or a tree. All that changed from there is
// what main, or a commit of it, has yet to get. For a job of which nothing landed, that is where its branch left main.
//
// A landing leaves the session's branch as it is. So what landed stands there in the session's own commits, and main
// may have lost it again since. It is no part of what is new.
func (r *Repo) since(ctx context.Context, j *job.Facts, work, main string) (string, error) {
	fork, err := r.git.Fork(ctx, work, main)
	if err != nil || j.Took == "" {
		return fork, err
	}

	if !r.git.Within(ctx, j.Took, work) {
		if r.git.Within(ctx, j.Landed, work) {
			return fork, nil // the session put its work on what landed
		}

		if rewrites, err := r.rewrites(ctx, j, work); err != nil || !rewrites {
			return fork, err
		}
	}

	// The session may have merged main since.
	tree, conflicts, err := r.git.Merge(ctx, "", j.Took, fork)
	if err != nil || len(conflicts) > 0 {
		return fork, err
	}

	return tree, nil
}

// strike checks out a commit in kiln's checkout, and deletes the spec there that the job built. So main never holds
// that beside the finished work. It returns the commit that main is to get.
func (r *Repo) strike(ctx context.Context, j *job.Facts, head string) (string, error) {
	tree := r.worktree(gateID)
	if err := shell.Clean(ctx, tree, head); err != nil || !j.Spec {
		return head, err
	}

	if there, err := r.git.Version(ctx, head, j.Source); err != nil || there == "" {
		return head, err
	}

	why := "docs(" + j.From + "): delete the spec, whose work is done"

	return tree.DeleteFile(ctx, j.Source, why)
}

// try has a job's work pass on main as it is now, and lands it. It fails with errMoved where main moved
// meanwhile.
func (r *Repo) try(ctx context.Context, j *job.Facts) (v job.Verdict, err error) {
	work := j.Lands
	if work == j.Work {
		v, err := r.unrecorded(ctx, j)
		if err == nil && j.Spec && v.Landed != "" && v.Landed != j.Passed {
			return r.discardBuilt(ctx, j, v) // no kiln deleted the spec with that work
		}

		if err != nil || v.Landed != "" {
			return v, err
		}
	} else if err := r.noteUnrecordedLanding(ctx, j); err != nil {
		return v, err
	}

	// Main may hold other rules by now, since both the wait for the lock and a gate take their time.
	c, m, err := r.rules(ctx, j)
	if err != nil {
		return v, err
	}

	workAccepted, err := r.workAccepted(ctx, c, m, j)
	if err != nil {
		return v, err
	}

	base, err := r.git.MainTip(ctx)
	if err != nil {
		return v, err
	}

	from, err := r.since(ctx, j, work, base)
	if err != nil {
		return v, err
	}

	files, err := r.settled(ctx, j, from, work)
	if err != nil {
		return v, err
	}

	if v, err := r.unread(ctx, j, base, files); err != nil || v.Tell != "" {
		return v, err
	}

	// The same work has passed already, as when the developer accepts it, and need not pass again.
	if work != j.Work || base != j.Base {
		why := "revert(" + j.From + "): take back a part of what landed" // where it only dropped commits that landed

		moved, conflicts, err := r.git.Rebase(ctx, base, from, work, j.Took, why)
		if err != nil {
			return v, err
		}

		if len(conflicts) > 0 {
			tell := "Main moved, and your work conflicts with it. Run `" + r.rebase(ctx, j, work) + "`, and resolve " +
				"the conflicts so that both changes keep their purpose. The files: " + strings.Join(conflicts, ", ")

			withdrawn, err := r.withdrawn(ctx, j, base)
			if withdrawn != "" {
				tell += "\n\nMain no longer holds " + withdrawn + ", which your work is for. Leave that as main has " +
					"it, also where it has another name there now. The developer then decides whether your work lands."
			}

			return job.Verdict{Note: "its work conflicts with main", Tell: tell}, err
		}

		head, err := r.strike(ctx, j, moved)
		if err != nil {
			return v, err
		}

		if tell, err := r.pass(ctx, c, m, j); err != nil || tell != "" {
			note, _, _ := strings.Cut(tell, "\n")
			return job.Verdict{Note: note, Tell: tell}, err
		}

		j.Pass = job.Pass{Work: work, Base: base, Moved: moved, Passed: head}
		// Nothing else leads to that commit, and the work may wait for weeks.
		if err := r.git.Keep(ctx, kept(j.ID), head); err != nil {
			return v, err
		}
	}

	err = r.book.Update(ctx, func(b *book.Book) error {
		if is, _ := b.Job(j.ID); is == nil || !is.Passed(j.Pass) {
			return errEnded
		}

		return nil
	})
	if err != nil {
		return v, err
	}

	g, err := r.guard(ctx, c, m, j)
	if err != nil {
		return v, err
	}

	if !j.MayLand(g, workAccepted) {
		return job.Verdict{Note: whyWaits(g, j.Accepted != nil), Held: &g}, nil
	}

	j.Accepted = j.AcceptCovers(g)

	moved, refused, err := r.move(ctx, j.Passed)
	if err != nil || refused != "" {
		return job.Verdict{Note: refused, Held: &g}, err
	}

	if !moved {
		return v, errMoved
	}

	return r.landed(context.WithoutCancel(ctx), j)
}

// unread has the session read each of the files that main holds in another version than it read, or than its branch
// holds. Without that, main would lose a spec that nobody built, or a bug that nobody fixed.
func (r *Repo) unread(ctx context.Context, j *job.Facts, tip string, files []string) (job.Verdict, error) {
	if len(files) == 0 {
		return job.Verdict{}, nil
	}

	now, err := r.git.Versions(ctx, tip, files...)
	if err != nil {
		return job.Verdict{}, err
	}

	_, was, err := r.forkVersions(ctx, j.Lands, tip, files)
	if err != nil {
		return job.Verdict{}, err
	}

	maps.DeleteFunc(now, func(file, is string) bool { return is == was[file] && is == j.Read[file] })

	if len(now) == 0 {
		return job.Verdict{}, nil
	}

	names := slices.Sorted(maps.Keys(now))

	return job.Verdict{Note: "it has not read what main holds of " + strings.Join(names, ", "), Read: now,
		Tell: reread(r.rebase(ctx, j, j.Lands), names...)}, nil
}

// unrecorded is the verdict on a job's work that passed, and that main holds though the book may not say so. A kiln may
// have been killed right after it moved main, or the developer merged the work. It is the zero value where main lacks
// that work.
func (r *Repo) unrecorded(ctx context.Context, j *job.Facts) (job.Verdict, error) {
	switch {
	case r.git.Within(ctx, j.Passed, git.Main):
		return r.landed(ctx, j)
	case r.git.Within(ctx, j.Work, git.Main):
		return r.merged(ctx, j)
	}

	return job.Verdict{}, nil
}

// kept is the ref that keeps the commit of a job that last passed. git would take kiln/<id> for one in refs/kiln.
func kept(id string) string { return "refs/kiln-passed/" + id }

// leftUnsaid is whether a session has yet to hear why its work was refused, though the kiln that refused it had the
// time to say so. A hook holds no lock as it does.
func leftUnsaid(j *job.Facts) bool { return j.Unsaid != nil && time.Since(j.Changed) > settles }
