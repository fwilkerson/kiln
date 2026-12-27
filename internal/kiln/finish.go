package kiln

import (
	"cmp"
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
	// held is the job's Held from now on.
	held string
	// root is the job's Root from now on, where its work came to main.
	root string
}

// owesReview is whether a job's work still needs the project's review before it can land.
func (j *Job) owesReview(c Config, m Monitor) bool {
	return c.Review != "" && !j.Reviewed && (j.Spec || m.Review)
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

// built is whether a build's work changes more than specs and reports, where a session only says something. No check
// tells whether a spec is built, as a monitor's does for a fix, and the spec goes from main with whatever lands.
func (r *Repo) built(ctx context.Context, j *Job, work string) (bool, error) {
	from, err := r.since(ctx, j, work, trunkRef)
	if err != nil {
		return false, err
	}

	files, err := gitList(ctx, r.Top, changes(from, work, "--name-only", "--no-renames"))
	says := func(file string) bool { return under(file, specs) || under(file, reports) }
	return slices.ContainsFunc(files, func(file string) bool { return !says(file) }), err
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

		if lands && v.landed == "" && !j.lands(at) {
			return nil // the developer said more meanwhile, so this is no longer what they wait for
		}

		if v.landed != "" {
			j.Landed, j.Took, j.Commits = v.landed, at, append(j.Commits, v.commits...)
			j.Root = cmp.Or(v.root, j.Root)
		}

		if lands && !j.lands(at) {
			// They said more just as the work came to main. The job goes on, and is judged as that turn ends.
			j.Held, j.Reviewed, j.Note = "", false, ""
			b.log(Event{What: string(Landed), Job: id, From: j.From, Note: v.said, Commits: j.Commits})
			return nil
		}

		j.Lands = ""
		// A session that heard this before, and committed nothing since, will not do it. The developer has to step in.
		told := fmt.Sprintf("%s %v at %s", v.note, v.read, at)
		if v.tell != "" && j.Rounds < c.Rounds && j.Told != told {
			tell, j.Told = v.tell, told
			j.Rounds++
			if j.Read == nil {
				j.Read = map[string]string{}
			}

			maps.Copy(j.Read, v.read)
			if j.State != Working {
				b.to(j, Working, "", "")
			}

			j.Note, j.Said = v.note, ""
			b.log(Event{What: Refused, Job: id, From: j.From, Note: v.note})
			return nil
		}

		j.Held, j.Accepted = v.held, "" // an accept lasts only while the session repairs the work
		if v.landed != "" || v.state == Asks {
			j.Reviewed = false // what the session does after this is new work, and needs a review of its own
		}

		if j.Prompts == prompts { // else the developer gave the session more to do, and the job goes on
			b.to(j, v.state, v.note, v.said)
		}

		return nil
	})

	return tell, err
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

	work, v, err := r.judge(ctx, j)
	if err != nil {
		v = verdict{state: Stuck, note: quoted("kiln could not go on with its work", err)}
	}

	if err != nil || work == "" {
		head, err := git(ctx, r.Tree(id), "rev-parse", "HEAD")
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
			kept.Lands, kept.Said = work, said
			if kept.Prompts != j.Prompts {
				kept.Lands = "" // the developer said more just now, and that turn ends too
			}
		}

		return err
	})
	if err != nil {
		return "", err
	}

	return r.bring(ctx, id)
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

	if j.owesReview(c, m) {
		return "", verdict{state: Stuck, note: "it has no review of its work", tell: "This work has not landed, " +
			"since you have no findings of `" + c.Review + "` on it. The developer asks for that review in " +
			".kiln/kiln.json."}, nil
	}

	return work, v, nil
}

// left lists what a job's worktree holds that is not committed. The developer's git may be set to hide new files.
func (r *Repo) left(ctx context.Context, id string) (string, error) {
	return git(ctx, r.Tree(id), "status", "--porcelain", "--untracked-files=normal")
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

// without commits the end of a file in a worktree. The commit says why, and how to print it.
func (r *Repo) without(ctx context.Context, tree, file, why string) error {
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
