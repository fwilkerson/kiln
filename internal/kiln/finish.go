package kiln

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// verdict is what kiln decides as a session ends its turn.
type verdict struct {
	state State
	note  string // kiln's word on why
	said  string // the session's, where that tells why
	// tell is what the session has to do before its work can land. "" lets its turn end.
	tell string
	// read holds the specs and reports that tell has the session read, as in the job's Read.
	read map[string]string
	// landed is the job's Landed from now on, where its work came to main just now. commits are those that main got by
	// it, the oldest first.
	landed  string
	commits []string
	// settled is the job's Settled from now on, where main lost its [Job.Source] by that.
	settled string
	// held is the job's Held from now on.
	held *guarded
	// root is the job's Root from now on, where its work came to main.
	root string
}

// mayOweReview is whether what a job's session commits next needs the project's review before it can land.
func (j *Job) mayOweReview(c Config, m Monitor) bool {
	return c.Review != "" && !j.Reviewed.open() && (j.Spec || m.Review)
}

// astray says what the session has to do where its worktree is not on the job's branch, or "". Only that branch lands.
func (r *Repo) astray(ctx context.Context, id string) (tell string, err error) {
	tree := r.Tree(id)
	if on, err := git(ctx, tree, "symbolic-ref", "--quiet", "HEAD"); err == nil && on == ref(id) {
		return "", nil
	}

	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		dir, err := git(ctx, tree, "rev-parse", "--path-format=absolute", "--git-path", state)
		if err != nil {
			return "", err
		}

		if _, err := os.Stat(dir); err == nil {
			return "A rebase is under way in your worktree. Finish it with `git rebase --continue`.", nil
		}
	}

	return fmt.Sprintf("Your worktree is not on the branch `kiln/%s`, and only that one lands. Check out a commit "+
		"that holds all of your work, and run `git checkout -B kiln/%s`.", id, id), nil
}

// between names the commits after one up to another, the oldest first.
func (r *Repo) between(ctx context.Context, after, to string) ([]string, error) {
	out, err := git(ctx, r.Top, "rev-list", "--reverse", after+".."+to)
	return strings.Fields(out), err
}

// built is whether a build's work changes more than specs and reports. No check tells whether a spec is built, as a
// monitor's does for a fix, and the spec goes from main with whatever lands.
func (r *Repo) built(ctx context.Context, j *Job, work string) (bool, error) {
	from, err := r.since(ctx, j, work, trunkRef)
	if err != nil {
		return false, err
	}

	return r.differs(ctx, from, work)
}

// committed is the first step of the way to main, and a review waits for it too. work is the last commit of the
// session, or "" where main lacks nothing of it. The verdict tells the session what to do where that is not all of its
// work.
func (r *Repo) committed(ctx context.Context, j *Job) (work string, v verdict, err error) {
	if tell, err := r.astray(ctx, j.ID); err != nil || tell != "" {
		return "", verdict{state: Stuck, note: "its worktree is not on its branch", tell: tell}, err
	}

	left, work, err := r.unlanded(ctx, j)
	if err != nil || left == "" {
		return work, verdict{}, err
	}

	return work, verdict{state: Stuck, note: "it left changes that are not committed", tell: "Your worktree holds " +
		"changes that are not committed. Commit those that belong to your work, and delete the rest. If you need the " +
		"developer first, ask with the AskUserQuestion tool.\n\n" + left}, nil
}

// decide enters a verdict in the book, and returns what the session must do next, or "". at is the commit that the
// verdict is on, and prompts the job's Prompts as its turn ended. lands is whether that commit was on its way to main.
func (r *Repo) decide(ctx context.Context, id string, v verdict, at string, prompts int, lands bool) (tell string,
	err error,
) {
	c, err := r.Config(ctx)
	if err != nil {
		v.tell = "" // the developer has to see to that first, and a landing must not start over until they do
	}

	err = r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err != nil {
			return err
		}

		tell = b.decided(j, v, at, prompts, lands, c.Rounds)

		return nil
	})

	return tell, err
}

// deleteFileAndCommit deletes a file in a worktree, and commits that. why is the commit's message, to which it adds the
// command that prints what the file held. Where the commit fails, the file is put back.
func (r *Repo) deleteFileAndCommit(ctx context.Context, tree, file, why string) error {
	tip, err := git(ctx, tree, "rev-parse", "HEAD")
	if err != nil {
		return err
	}

	if _, err = git(ctx, tree, "--literal-pathspecs", "rm", "--quiet", "--", file); err != nil {
		return err
	}

	why += fmt.Sprintf("\n\nTo print what it held:\n\ngit show %.12s:%s", tip, file)
	// --no-verify, since the project's hooks check code, and this only deletes Markdown.
	if _, err = git(ctx, tree, "commit", "--quiet", "--no-verify", "-m", why); err != nil {
		_, back := git(context.WithoutCancel(ctx), tree,
			"--literal-pathspecs", "checkout", "--quiet", "HEAD", "--", file)

		return errors.Join(err, back)
	}

	return nil
}

// differs is whether two commits or trees differ in more than specs and reports, where a session only says something.
func (r *Repo) differs(ctx context.Context, a, b string) (bool, error) {
	files, err := gitList(ctx, r.Top, changes(a, b, "--name-only", "--no-renames"))
	says := func(file string) bool { return under(file, specs) || under(file, reports) }

	return slices.ContainsFunc(files, func(file string) bool { return !says(file) }), err
}

// finish decides what becomes of a job whose session ended its turn with the words said. It returns what the session
// must do next, or "" where its turn may end.
func (r *Repo) finish(ctx context.Context, id, said string) (tell string, err error) {
	if _, err := r.Config(ctx); err != nil {
		return "", err
	}

	// What the developer accepted lands first, and what the session did since is judged on top of it.
	unlock, err := r.claim(ctx, landing(id), "the end of a turn of "+id)
	if err != nil {
		return "", err
	}

	defer unlock()

	if tell, err := r.bring(ctx, id); err != nil || tell != "" {
		return tell, err
	}

	b, err := r.read()
	if err != nil {
		return "", err
	}

	j, err := b.job(id)
	if err != nil {
		return "", err
	}

	if j.Over() {
		// The job stays over, unless its session has work to land after all. Words to the session put it back to work.
		left, ahead, err := r.unlanded(ctx, j)
		if err != nil {
			return "", err
		}

		if left+ahead == "" {
			return "", r.update(ctx, func(b *book) error {
				if j := b.Jobs[id]; j != nil && j.Over() {
					j.Changed = time.Now() // its tab stays open for whoever reads this turn
				}

				return nil
			})
		}
	}

	var (
		work string
		v    verdict
	)
	if err = r.noteFoundVersions(ctx, j); err == nil {
		work, v, err = r.judge(ctx, j)
	}

	if err != nil {
		v = verdict{state: Stuck, note: quoted("kiln could not go on with its work", err)}
	}

	if err != nil || work == "" {
		head, err := r.head(ctx, id)
		if err != nil {
			return "", err
		}

		if v.state == Asks {
			v.said = said
		}

		return r.decide(ctx, id, v, head, j.Prompts, false)
	}

	err = r.update(ctx, func(b *book) error {
		kept, err := b.job(id)
		if err == nil {
			b.turned(kept, work, said, j.Prompts)
		}

		return err
	})
	if err != nil {
		return "", err
	}

	return r.bring(ctx, id)
}

// forkVersions names what each of some files held where the work up to a commit left main, which is the commit fork.
func (r *Repo) forkVersions(ctx context.Context, work, main string, files []string) (fork string,
	was map[string]string, err error,
) {
	if fork, err = git(ctx, r.Top, "merge-base", work, main); err != nil {
		return "", nil, err
	}

	was, err = r.versions(ctx, fork, files...)

	return fork, was, err
}

// foundVersions are the versions of the specs and reports that a job's work settles, where the session's branch got
// them from main and kiln did not have it read them. before is the session's last commit without them. Where git no
// longer knows that, it is what the work started from, so all of the work counts as new.
func (r *Repo) foundVersions(ctx context.Context, j *Job) (found map[string]string, before string, err error) {
	work, err := r.head(ctx, j.ID)
	if err != nil {
		return nil, "", err
	}

	from, err := r.since(ctx, j, work, trunkRef)
	if err != nil {
		return nil, "", err
	}

	files, err := r.settled(ctx, j, from, work)
	if err != nil {
		return nil, "", err
	}

	// The session may read the report of its bug long before it deletes that.
	if name := j.Source(); name != "" && !slices.Contains(files, name) {
		files = append(files, name)
	}

	if len(files) == 0 {
		return nil, "", nil
	}

	fork, found, err := r.forkVersions(ctx, work, trunkRef, files)
	if err != nil {
		return nil, "", err
	}

	maps.DeleteFunc(found, func(file, is string) bool { return is == j.Read[file] || slices.Contains(j.Had, is) })

	if len(found) == 0 {
		return nil, "", nil
	}

	// The log of the worktree, and not of the branch, which the session may have renamed.
	tips, err := git(ctx, r.Tree(j.ID), "log", "--walk-reflogs", "--format=%H", "HEAD")
	if err != nil {
		return nil, "", err
	}

	for tip := range strings.FieldsSeq(tips) {
		_, had, err := r.forkVersions(ctx, tip, trunkRef, slices.Collect(maps.Keys(found)))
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

// head is the last commit in a job's worktree. The session may have left its branch, or renamed it.
func (r *Repo) head(ctx context.Context, id string) (string, error) {
	return git(ctx, r.Tree(id), "rev-parse", "HEAD")
}

// judge looks at what a session left in its worktree, and changes nothing there. work is the commit that is to land.
// Where it is "", the verdict says why none is.
func (r *Repo) judge(ctx context.Context, j *Job) (work string, v verdict, err error) {
	work, v, err = r.committed(ctx, j)
	if err != nil || v.tell != "" {
		return "", v, err
	}

	if work == "" {
		if j.Work != j.Took && r.within(ctx, j.Work, trunkRef) {
			return j.Work, v, nil // the developer merged it, which kiln has yet to note
		}

		return "", verdict{state: Asks}, nil
	}

	if j.Spec {
		if built, err := r.built(ctx, j, work); err != nil || !built {
			return "", verdict{state: Asks}, err
		}
	}

	c, m, err := r.rules(ctx, j)
	if err != nil {
		return "", v, err
	}

	unreviewed, err := r.unreviewedPart(ctx, c, m, j, work)
	if err != nil {
		return "", v, err
	}

	if unreviewed != "" {
		return "", verdict{state: Stuck, note: "it has no review of " + unreviewed, tell: "This work has not landed, " +
			"since you have no findings of `" + c.Review + "` on " + unreviewed + ". The developer asks for that " +
			"review in .kiln/kiln.json."}, nil
	}

	return work, v, nil
}

// left lists what a job's worktree holds that is not committed. The developer's git may be set to hide new files.
func (r *Repo) left(ctx context.Context, id string) (string, error) {
	return git(ctx, r.Tree(id), "status", "--porcelain", "--untracked-files=normal")
}

// noteFoundVersions notes what [Repo.foundVersions] returns, in the book and in j.
func (r *Repo) noteFoundVersions(ctx context.Context, j *Job) error {
	found, before, err := r.foundVersions(ctx, j)
	if err != nil || len(found) == 0 {
		return err
	}

	return r.update(ctx, func(b *book) error {
		is, err := b.job(j.ID)
		if err == nil {
			is.foundVersions(found, before)
			*j = *is
		}

		return err
	})
}

// recheck says what the monitor's check still finds in a job's work, or "".
func (r *Repo) recheck(ctx context.Context, j *Job, m Monitor) string {
	items, err := m.look(ctx, r.Tree(gateID), "")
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
		m.Name, tail(items[0], 40), m.Check, filepath.Join(monitors, m.Name+".md"))
}

// rules are the settings that a job's work has to meet, as main holds them now. A spec has no monitor.
func (r *Repo) rules(ctx context.Context, j *Job) (c Config, m Monitor, err error) {
	c, err = r.Config(ctx)
	if err == nil && !j.Spec {
		m, err = r.monitor(ctx, j.From)
	}

	return c, m, err
}

// unlanded is what would go with a job's worktree and its branch. left are changes that are not committed, and ahead is
// the last commit where main lacks some of the work up to it.
func (r *Repo) unlanded(ctx context.Context, j *Job) (left, ahead string, err error) {
	if left, err = r.left(ctx, j.ID); err != nil {
		return "", "", err
	}

	// The session may have left its branch.
	heads, err := git(ctx, r.Tree(j.ID), "rev-parse", "HEAD", ref(j.ID))
	if err != nil {
		return "", "", err
	}

	for head := range strings.FieldsSeq(heads) {
		if news, err := r.news(ctx, j, head); err != nil {
			return "", "", err
		} else if news {
			return left, head, nil
		}
	}

	return left, "", nil
}

// unreviewedPart names the part of a job's work up to a commit that still needs the project's review, or is "".
func (r *Repo) unreviewedPart(ctx context.Context, c Config, m Monitor, j *Job, work string) (string, error) {
	switch {
	case !j.mayOweReview(c, m):
		return "", nil
	case j.Reviewed == nil:
		return "the work", nil
	}

	changed, err := r.hasChangedSince(ctx, work, j.Reviewed.Until)
	if err != nil || !changed {
		return "", err
	}

	return fmt.Sprintf("what was asked for and done after %.12s", j.Reviewed.Until), nil
}
