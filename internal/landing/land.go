package landing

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
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
)

// Reread is what a job's session has to do before main can lose some specs or reports: read what main holds of them.
func (w *Way) Reread(ctx context.Context, id string, files ...string) (tell string, err error) {
	j, err := w.book.Job(id)
	if err != nil {
		return "", err
	}

	return reread(w.rebaseCommand(ctx, &j, job.Branch(id)), files...), nil
}

// gateID names the checkout in which kiln has work pass, as an ID names the worktree of a job. Only the kiln that holds
// the lock for [book.MovingMain] works there. It stays from one gate to the next, with the files that git ignores.
const gateID = ".gate"

// gateTime bounds one run of the gate.
const gateTime = time.Hour

// whyDeleteMerged is the subject of the commit that deletes a spec whose build the developer merged themselves.
const whyDeleteMerged = "docs: delete what is done"

// errEnded is why kiln stops on the way to main: the developer said more to the session, or dropped the job.
var errEnded = errors.New("the work is no longer on its way to main")

// errUnread is why kiln does not delete a file that main holds in another version than the session read.
var errUnread = errors.New("its session has not read what main holds")

// errMoved is why work has to pass once more: main moved while it did.
var errMoved = errors.New("main moved")

// checkOutWithoutSpec checks out a commit in kiln's checkout, and deletes the spec there that the job built. So main
// never holds that beside the finished work. It returns the commit that main is to get.
func (w *Way) checkOutWithoutSpec(ctx context.Context, j *job.Facts, head string) (string, error) {
	tree := w.worktree(gateID)
	if err := shell.Clean(ctx, tree, head); err != nil || !j.Spec {
		return head, err
	}

	if there, err := w.git.Version(ctx, head, j.Source); err != nil || there == "" {
		return head, err
	}

	return tree.DeleteFile(ctx, j.Source, whyDeleteSpec(j.From))
}

// deleteBuiltSpec has a spec go from main whose build the developer merged themselves, unless the spec changed since. v
// is the verdict on that merge. The caller holds the lock for [book.MovingMain].
func (w *Way) deleteBuiltSpec(ctx context.Context, j *job.Facts, v job.Verdict) (job.Verdict, error) {
	var is []string

	for _, commit := range []string{git.Main, j.Base, j.Work} {
		version, err := w.git.Version(ctx, commit, j.Source)
		if err != nil {
			return job.Verdict{}, err
		}

		is = append(is, version)
	}

	if is[0] == "" || !slices.Contains(is[1:], is[0]) {
		return v, nil
	}

	_, err := w.deleteSource(ctx, j, is[0], whyDeleteMerged)
	if errors.Is(err, errUnread) {
		return v, nil
	}

	if err != nil {
		return job.Verdict{}, err
	}

	merge := v.Landed
	if v.Landed, err = w.git.MainTip(ctx); err == nil && v.Landed != merge {
		v.Commits = append(v.Commits, v.Landed)
	}

	return v, err
}

// deleteReport deletes from main the report that a job is for, where it needs no fix. tell is what the session has to
// do first, or "".
func (w *Way) deleteReport(ctx context.Context, j *job.Facts, why string) (tell string, err error) {
	unlock, err := w.book.Lock(ctx, book.MovingMain(j.ID))
	if err != nil {
		return "", err
	}

	defer unlock()

	now, err := w.deleteSource(ctx, j, j.Read[j.Source], "docs(bugs): delete a report that needs no fix\n\n"+why)
	if !errors.Is(err, errUnread) {
		return "", err
	}

	head, err := w.worktree(j.ID).Head(ctx)
	if err != nil {
		return "", err
	}

	return reread("git rebase main", j.Source), w.book.Update(ctx, func(b *book.Book) error {
		kept, err := b.Job(j.ID)
		if err == nil {
			kept.MustRead(map[string]string{j.Source: now}, head)
		}

		return err
	})
}

// deleteSource deletes a job's Source from main, in a commit of its own that says why. Where main holds another
// version than read, it fails with errUnread, and returns that one. The caller holds the lock for [book.MovingMain].
func (w *Way) deleteSource(ctx context.Context, j *job.Facts, read, why string) (now string, err error) {
	for {
		tree := w.worktree(gateID)
		if err := shell.Clean(ctx, tree, git.Main); err != nil {
			return "", err
		}

		// The commit below stands on this one, so main cannot get another version meanwhile.
		tip, err := tree.Head(ctx)
		if err != nil {
			return "", err
		}

		now, err := w.git.Version(ctx, tip, j.Source)
		if err != nil || now == "" {
			return "", err // it is gone already, as where kiln was cut off here
		}

		if now != read {
			return now, errUnread
		}

		head, err := tree.DeleteFile(ctx, j.Source, why)
		if err != nil {
			return "", err
		}

		if err := w.git.Keep(ctx, settledRef(j.ID), head); err != nil {
			return "", err
		}

		// This comes before main moves, since kiln may be cut off right after that. Until main holds the commit, the
		// mark stands for nothing.
		err = w.book.Update(ctx, func(b *book.Book) error {
			kept, err := b.Job(j.ID)
			if err == nil {
				kept.Settled(head)
			}

			return err
		})
		if err != nil {
			return "", err
		}

		moved, refused, err := w.move(ctx, head)
		if refused != "" {
			return "", errors.New(refused)
		}

		if err != nil || moved {
			return "", err
		}
	}
}

// finishLanding takes the work in a job's Lands to main, if there is any, or finds what keeps it from there. It goes by
// the book, so it goes on where a kiln was killed. It returns what the session has to do, or "". The caller holds the
// lock for [book.Landing].
func (w *Way) finishLanding(ctx context.Context, id string) (tell string, err error) {
	j, err := w.book.Job(id)
	if err != nil || !j.Landing() {
		return "", err
	}

	work, said := j.Lands, j.Said

	during, stop := context.WithCancel(ctx)
	defer stop()

	go func() {
		// The gate may take an hour, and nobody waits for it once the developer said more.
		for during.Err() == nil {
			if now, err := w.book.Read(); err == nil {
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

	v, err := w.landInTurn(during, &j)
	switch {
	case ctx.Err() != nil && v.Landed == "":
		return "", ctx.Err() // the job's Lands stays, and another kiln goes on
	case errors.Is(err, errEnded), during.Err() != nil && v.Landed == "":
		return "", nil
	case err != nil:
		v = job.Verdict{Note: plain.ErrorNote("kiln could not go on with its work", err)}
	}

	v.Said = said

	return w.decide(context.WithoutCancel(ctx), id, v, work, j.Prompts, true)
}

// gate runs the project's commands in kiln's checkout. It returns how long they took, and what the first one to fail
// printed, or "".
func (w *Way) gate(ctx context.Context, c settings.Config, j *job.Facts) (seconds float64, failure string, err error) {
	ctx, cancel := context.WithTimeout(ctx, gateTime)
	defer cancel()

	start, what := time.Now(), book.Passed

	for _, command := range c.Gate {
		var out bytes.Buffer

		err := shell.Run(ctx, w.worktree(gateID).Dir, command, &out, &out)
		if errors.Is(err, context.Canceled) {
			return 0, "", err
		}

		if err != nil {
			what = job.Refused

			failure = fmt.Sprintf("The gate failed: %s, %v.", plain.CodeSpan(command), err)

			log, err := w.book.KeepOutput(j.ID, out.Bytes())
			if err != nil {
				return 0, "", err
			}

			failure += fmt.Sprintf(" All it printed is in %s. The end of it:\n\n%s", plain.CodeSpan(log),
				plain.Tail(out.String(), 80))

			break
		}
	}

	seconds = time.Since(start).Seconds()

	return seconds, failure, w.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		e := book.EventOf(j, what, "")
		e.Seconds = seconds
		b.Log(e)

		return nil
	})
}

// landInTurn takes the work in a job's Lands as far towards main as it gets, one job at a time.
func (w *Way) landInTurn(ctx context.Context, j *job.Facts) (job.Verdict, error) {
	unlock, err := w.book.Lock(ctx, book.MovingMain(j.ID))
	if err != nil {
		return job.Verdict{}, err
	}

	defer unlock()

	// The developer may commit to main while the work passes, and then it has to pass once more.
	for {
		if v, err := w.try(ctx, j); !errors.Is(err, errMoved) {
			return v, err
		}
	}
}

// landedVerdict is the verdict on a job's work that came to main as it passed.
func (w *Way) landedVerdict(ctx context.Context, j *job.Facts) (v job.Verdict, err error) {
	v = job.Verdict{Landed: j.Passed, Took: j.Work, Root: w.root(ctx, j, j.Work, j.Base)}
	v.Saw = w.saw(ctx, j, false)

	if v.Commits, err = w.git.Commits(ctx, j.Base, j.Passed); err == nil {
		v.Settled, err = w.settledBy(ctx, j, j.Passed)
	}

	return v, err
}

// mergedVerdict is the verdict on a job's work that passed, and that the developer merged themselves.
func (w *Way) mergedVerdict(ctx context.Context, j *job.Facts) (v job.Verdict, err error) {
	v = job.Verdict{Took: j.Work, Root: w.root(ctx, j, j.Work, j.Base)}
	v.Saw = w.saw(ctx, j, true)

	if v.Landed, err = w.git.MainTip(ctx); err != nil {
		return job.Verdict{}, err
	}

	if v.Commits, err = w.git.Commits(ctx, j.Base, j.Work); err == nil {
		v.Settled, err = w.settledBy(ctx, j, j.Work)
	}

	return v, err
}

// move has main take the commit head. It does not where main holds a commit that head lacks. refused says why main
// cannot move, such as for a change in its checkout that is not committed.
func (w *Way) move(ctx context.Context, head string) (moved bool, refused string, err error) {
	moved, why, err := w.git.MoveMain(ctx, head)
	if why != nil {
		refused = plain.ErrorNote("Its work passed, and cannot land in "+plain.CodeSpan(why.Dir), why.Why)
	}

	return moved, refused, err
}

// noteUnrecordedLanding notes work of a job that is on main already, as [Way.unrecordedLanding] finds it. The session
// has work after that by now, since a person told it more.
func (w *Way) noteUnrecordedLanding(ctx context.Context, j *job.Facts) error {
	if j.Work == j.Took {
		return nil
	}

	v, err := w.unrecordedLanding(ctx, j)
	if err != nil || v.Landed == "" {
		return err
	}

	return w.book.Update(ctx, func(b *book.Book) error {
		is, _ := b.Job(j.ID)
		if is == nil || !is.WasOnMain(v.OnMain, j.Lands) {
			return errEnded
		}

		*j = is.Facts()

		return nil
	})
}

// runChecks runs the gate and the monitor's check in kiln's checkout, which holds the work. It returns how long the
// gate took, and what the session has to do, or "".
func (w *Way) runChecks(
	ctx context.Context, c settings.Config, m settings.Monitor, j *job.Facts,
) (seconds float64, tell string, err error) {
	seconds, failure, err := w.gate(ctx, c, j)
	if err != nil {
		return 0, "", err
	}

	if left, err := w.worktree(gateID).Uncommitted(ctx); err != nil {
		return 0, "", err
	} else if failure == "" && left != "" {
		failure = "The gate passed, and left changes that are not committed. Main would lack them. Commit those that " +
			"belong to your work, and have git ignore the rest.\n\n" + left
	}

	if failure == "" && m.Check != "" && m.Recheck {
		failure = w.recheck(ctx, j, m)
	}

	if err := ctx.Err(); err != nil {
		return 0, "", err // which may be all that failed
	}

	if failure != "" {
		failure += "\n\nThis ran in a clean checkout of kiln's own, where your commits stand on main. It lacks the " +
			"files that git ignores in your worktree. See to it in your worktree, commit, and finish again."
	}

	return seconds, failure, nil
}

// try has a job's work pass on main as it is now, and lands it. It fails with errMoved where main moved
// meanwhile.
func (w *Way) try(ctx context.Context, j *job.Facts) (v job.Verdict, err error) {
	work := j.Lands
	if work == j.Work {
		v, err := w.unrecordedLanding(ctx, j)
		if err == nil && j.Spec && v.Landed != "" && v.Landed != j.Passed {
			return w.deleteBuiltSpec(ctx, j, v) // no kiln deleted the spec with that work
		}

		if err != nil || v.Landed != "" {
			return v, err
		}
	} else if err := w.noteUnrecordedLanding(ctx, j); err != nil {
		return v, err
	}

	// Main may hold other rules by now, since both the wait for the lock and a gate take their time.
	c, m, err := w.rules(ctx, j)
	if err != nil {
		return v, err
	}

	workAccepted, err := w.workAccepted(ctx, c, m, j)
	if err != nil {
		return v, err
	}

	base, err := w.git.MainTip(ctx)
	if err != nil {
		return v, err
	}

	from, err := w.startOfWork(ctx, j, work, base)
	if err != nil {
		return v, err
	}

	files, err := w.settledFiles(ctx, j, from, work)
	if err != nil {
		return v, err
	}

	if v, err := w.unread(ctx, j, base, files); err != nil || v.Tell != "" {
		return v, err
	}

	// The same work has passed already, as when the developer accepts it, and need not pass again.
	if work != j.Work || base != j.Base {
		why := "revert(" + j.From + "): take back a part of what landed" // where it only dropped commits that landed

		moved, conflicts, err := w.git.Rebase(ctx, base, from, work, j.Took, why)
		if err != nil {
			return v, err
		}

		if len(conflicts) > 0 {
			tell := "Main moved, and your work conflicts with it. Run `" + w.rebaseCommand(ctx, j, work) + "`, and " +
				"resolve the conflicts so that both changes keep their purpose. The files: " +
				strings.Join(conflicts, ", ")

			withdrawn, err := w.withdrawn(ctx, j, base)
			if withdrawn != "" {
				tell += "\n\nMain no longer holds " + withdrawn + ", which your work is for. Leave that as main has " +
					"it, also where it has another name there now. The developer then decides whether your work lands."
			}

			return job.Verdict{Note: "its work conflicts with main", Tell: tell}, err
		}

		head, err := w.checkOutWithoutSpec(ctx, j, moved)
		if err != nil {
			return v, err
		}

		seconds, tell, err := w.runChecks(ctx, c, m, j)
		if err != nil || tell != "" {
			note, _, _ := strings.Cut(tell, "\n")
			return job.Verdict{Note: note, Tell: tell}, err
		}

		j.Pass = job.Pass{Work: work, Base: base, Moved: moved, Passed: head, GateSeconds: seconds}
		// Nothing else leads to that commit, and the work may wait for weeks.
		if err := w.git.Keep(ctx, passedRef(j.ID), head); err != nil {
			return v, err
		}
	}

	err = w.book.Update(ctx, func(b *book.Book) error {
		if is, _ := b.Job(j.ID); is == nil || !is.Passed(j.Pass) {
			return errEnded
		}

		return nil
	})
	if err != nil {
		return v, err
	}

	g, err := w.changeToAccept(ctx, c, m, j)
	if err != nil {
		return v, err
	}

	if !j.MayLand(g, workAccepted) {
		return job.Verdict{Note: whyWaits(g, j.Accepted != nil), Held: &g, Saw: w.saw(ctx, j, false)}, nil
	}

	j.Accepted = j.AcceptCovers(g)

	moved, refused, err := w.move(ctx, j.Passed)
	if err != nil || refused != "" {
		return job.Verdict{Note: refused, Held: &g, Saw: w.saw(ctx, j, false)}, err
	}

	if !moved {
		return v, errMoved
	}

	return w.landedVerdict(context.WithoutCancel(ctx), j)
}

// unread has the session read each of the files that main holds in another version than it read, or than its branch
// holds. Without that, main would lose a spec that nobody built, or a bug that nobody fixed.
func (w *Way) unread(ctx context.Context, j *job.Facts, tip string, files []string) (job.Verdict, error) {
	if len(files) == 0 {
		return job.Verdict{}, nil
	}

	now, err := w.git.Versions(ctx, tip, files...)
	if err != nil {
		return job.Verdict{}, err
	}

	_, was, err := w.forkVersions(ctx, j.Lands, tip, files)
	if err != nil {
		return job.Verdict{}, err
	}

	maps.DeleteFunc(now, func(file, is string) bool { return is == was[file] && is == j.Read[file] })

	if len(now) == 0 {
		return job.Verdict{}, nil
	}

	names := slices.Sorted(maps.Keys(now))

	return job.Verdict{Note: "it has not read what main holds of " + strings.Join(names, ", "), Read: now,
		Tell: reread(w.rebaseCommand(ctx, j, j.Lands), names...)}, nil
}

// unrecordedLanding is the verdict on a job's work that passed, and that main holds though the book may not say so. A
// kiln may have been killed right after it moved main, or the developer merged the work. It is the zero value where
// main lacks that work.
func (w *Way) unrecordedLanding(ctx context.Context, j *job.Facts) (job.Verdict, error) {
	switch {
	case w.git.Within(ctx, j.Passed, git.Main):
		return w.landedVerdict(ctx, j)
	case w.git.Within(ctx, j.Work, git.Main):
		return w.mergedVerdict(ctx, j)
	}

	return job.Verdict{}, nil
}

// passedRef is the ref that keeps the commit of a job that last passed. git would take kiln/<id> for one in refs/kiln.
func passedRef(id string) string { return "refs/kiln-passed/" + id }

// reread tells a session of specs and reports that main holds in a version it has not read. The session may have
// deleted them in its worktree. rebase is the command by which it puts its work on main.
func reread(rebase string, files ...string) string {
	return "Main holds a version of " + strings.Join(files, ", ") + " that you have not read, and it goes from " +
		"main once you are done. Run `" + rebase + "`, read what `git show 'main:" +
		strings.Join(files, "' 'main:") + "'` prints, and see to what is new."
}

// settledRef is the ref that keeps the commit in a job's Settled. By it, kiln finds the same one on a main that the
// developer rebased.
func settledRef(id string) string { return "refs/kiln-settled/" + id }

// whyDeleteSpec is the subject of the commit that deletes a spec as its work lands.
func whyDeleteSpec(spec string) string {
	return "docs(" + spec + "): delete the spec, whose work is done"
}
