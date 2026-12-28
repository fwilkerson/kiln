package landing

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/monitor"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

// committed is the first step of the way to main, and a review waits for it too. work is the last commit of the
// session, or "" where main lacks nothing of it. The verdict tells the session what to do where that is not all of its
// work.
func (w *Way) committed(ctx context.Context, j *job.Facts) (work string, v job.Verdict, err error) {
	if tell, err := w.offBranch(ctx, j.ID); err != nil || tell != "" {
		return "", job.Verdict{Note: "its worktree is not on its branch", Tell: tell}, err
	}

	left, work, err := w.unlanded(ctx, j)
	if err != nil || left == "" {
		return work, job.Verdict{}, err
	}

	return work, job.Verdict{Note: "it left changes that are not committed", Tell: "Your worktree holds " +
		"changes that are not committed. Commit those that belong to your work, and delete the rest. If you need the " +
		"developer first, ask with the AskUserQuestion tool.\n\n" + left}, nil
}

// decide enters a verdict in the book, and returns what the session must do next, or "". at is the commit that the
// verdict is on, and prompts the job's Prompts as its turn ended. lands is whether that commit was on its way to main.
func (w *Way) decide(ctx context.Context, id string, v job.Verdict, at string, prompts int, lands bool) (tell string,
	err error,
) {
	c, err := settings.ReadConfig(ctx, w.git)
	if err != nil {
		v.Tell = "" // the developer has to see to that first, and a landing must not start over until they do
	}

	err = w.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err != nil {
			return err
		}

		tell = j.Decide(v, at, prompts, lands, c.Rounds)

		return nil
	})

	return tell, err
}

// foundVersions are the versions of specs and reports that the session got by itself, as by a rebase on main, before
// kiln told it to read them. It may have built what is new there, so that work needs a review. It looks only at the
// files that go from main with the job's work, and at the job's Source. before is the session's last commit without
// them. Where git no longer knows that, it is what the work started from, so all of the work counts as new.
func (w *Way) foundVersions(ctx context.Context, j *job.Facts) (found map[string]string, before string, err error) {
	work, err := w.worktree(j.ID).Head(ctx)
	if err != nil {
		return nil, "", err
	}

	from, err := w.startOfWork(ctx, j, work, git.Main)
	if err != nil {
		return nil, "", err
	}

	files, err := w.settledFiles(ctx, j, from, work)
	if err != nil {
		return nil, "", err
	}

	// The session may read the report of its bug long before it deletes that.
	if name := j.Source; name != "" && !slices.Contains(files, name) {
		files = append(files, name)
	}

	if len(files) == 0 {
		return nil, "", nil
	}

	fork, found, err := w.forkVersions(ctx, work, git.Main, files)
	if err != nil {
		return nil, "", err
	}

	maps.DeleteFunc(found, func(file, is string) bool { return is == j.Read[file] || slices.Contains(j.Had, is) })

	if len(found) == 0 {
		return nil, "", nil
	}

	tips, err := w.worktree(j.ID).Heads(ctx)
	if err != nil {
		return nil, "", err
	}

	for _, tip := range tips {
		_, had, err := w.forkVersions(ctx, tip, git.Main, slices.Collect(maps.Keys(found)))
		if err != nil {
			continue // it shares nothing with main
		}

		maps.DeleteFunc(had, func(file, was string) bool { return was != found[file] })

		if len(had) == 0 {
			return found, tip, nil
		}
	}

	return found, fork, nil
}

// judge looks at what a session left in its worktree, and changes nothing there. work is the commit that is to land.
// Where it is "", the verdict says why none is.
func (w *Way) judge(ctx context.Context, j *job.Facts) (work string, v job.Verdict, err error) {
	work, v, err = w.committed(ctx, j)
	if err != nil || v.Tell != "" {
		return "", v, err
	}

	if work == "" {
		if j.Work != j.Took && w.git.Within(ctx, j.Work, git.Main) {
			return j.Work, v, nil // the developer merged it, which kiln has yet to note
		}

		return "", job.Verdict{}, nil
	}

	if j.Spec {
		// No check tells whether a spec is built, as a monitor's does for a fix. So a build has to change more than
		// specs and reports, since the spec goes from main with whatever lands.
		from, err := w.startOfWork(ctx, j, work, git.Main)
		if err != nil {
			return "", job.Verdict{}, err
		}

		if built, err := w.differs(ctx, from, work); err != nil || !built {
			return "", job.Verdict{}, err
		}
	}

	c, m, err := w.rules(ctx, j)
	if err != nil {
		return "", v, err
	}

	lacking, err := w.lackingReviews(ctx, c, m, j, work)
	if err != nil {
		return "", v, err
	}

	if len(lacking) > 0 {
		return "", job.Verdict{Note: "it lacks a review: " + strings.Join(lacking, ", "), Tell: "This work has not " +
			"landed, since you have no findings of " + strings.Join(lacking, ", nor of ") + ". The developer asks " +
			"for this in .kiln/kiln.json."}, nil
	}

	return work, v, nil
}

// noteFoundVersions notes what [Way.foundVersions] returns, in the book and in j.
func (w *Way) noteFoundVersions(ctx context.Context, j *job.Facts) error {
	found, before, err := w.foundVersions(ctx, j)
	if err != nil || len(found) == 0 {
		return err
	}

	return w.book.Update(ctx, func(b *book.Book) error {
		is, err := b.Job(j.ID)
		if err == nil {
			is.FoundVersions(found, before)
			*j = is.Facts()
		}

		return err
	})
}

// offBranch says what the session has to do where its worktree is not on the job's branch, or "". Only that branch
// lands.
func (w *Way) offBranch(ctx context.Context, id string) (tell string, err error) {
	tree := w.worktree(id)
	if tree.Branch(ctx) == job.Branch(id) {
		return "", nil
	}

	if rebasing, err := tree.Rebasing(ctx); err != nil {
		return "", err
	} else if rebasing {
		return "A rebase is under way in your worktree. Finish it with `git rebase --continue`.", nil
	}

	return fmt.Sprintf("Your worktree is not on the branch `kiln/%s`, and only that one lands. Check out a commit "+
		"that holds all of your work, and run `git checkout -B kiln/%s`.", id, id), nil
}

// recheck says what the monitor's check still finds in a job's work, or "".
func (w *Way) recheck(ctx context.Context, j *job.Facts, m settings.Monitor) string {
	items, err := monitor.Check(ctx, m, w.worktree(gateID).Dir, "")
	if err != nil {
		return fmt.Sprintf("On your work, %v", err)
	}

	if m.Lines && !slices.Contains(items, j.Item) || len(items) == 0 {
		return ""
	}

	if m.Lines {
		items = []string{j.Item}
	}

	return fmt.Sprintf("The check of the monitor %s still finds this in your work:\n\n%s\n\nThe check is `%s`, in %s.",
		m.Name, plain.Tail(items[0], 40), m.Check, filepath.Join(settings.Monitors, m.Name+".md"))
}

// rules are the settings that a job's work has to meet, as main holds them now. A spec has no monitor.
func (w *Way) rules(ctx context.Context, j *job.Facts) (c settings.Config, m settings.Monitor, err error) {
	c, err = settings.ReadConfig(ctx, w.git)
	if err == nil && !j.Spec {
		m, err = settings.ReadMonitor(ctx, w.git, j.From)
	}

	return c, m, err
}

// unlanded is what would go with a job's worktree and its branch. left are changes that are not committed, and ahead is
// the last commit where main lacks some of the work up to it.
func (w *Way) unlanded(ctx context.Context, j *job.Facts) (left, ahead string, err error) {
	if left, err = w.worktree(j.ID).Uncommitted(ctx); err != nil {
		return "", "", err
	}

	// The session may have left its branch.
	head, err := w.worktree(j.ID).Head(ctx)
	if err != nil {
		return "", "", err
	}

	tip, err := w.git.BranchTip(ctx, job.Branch(j.ID))
	if err != nil {
		return "", "", err
	}

	for _, head := range []string{head, tip} {
		if lacks, err := w.mainLacks(ctx, j, head); err != nil {
			return "", "", err
		} else if lacks {
			return left, head, nil
		}
	}

	return left, "", nil
}
