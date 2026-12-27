package kiln

import (
	"bytes"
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

// built is whether a build's branch changes more than specs and reports, where a session only says something. No check
// tells whether a spec is built, as a monitor's does for a fix, and the spec goes from main with whatever lands.
func (r *Repo) built(ctx context.Context, id string) (bool, error) {
	tree := r.Tree(id)
	from, err := git(ctx, tree, "merge-base", "HEAD", trunkRef)
	if err != nil {
		return false, err
	}

	files, err := gitList(ctx, tree, changes(from, "HEAD", "--name-only", "--no-renames"))
	says := func(file string) bool { return under(file, specs) || under(file, reports) }
	return slices.ContainsFunc(files, func(file string) bool { return !says(file) }), err
}

// committed is the first step of the way to main, and a review waits for it too. ahead lists the commits that main
// lacks. The verdict tells the session what to do where they are not all of its work.
func (r *Repo) committed(ctx context.Context, id string) (ahead string, v verdict, err error) {
	if tell, err := r.astray(ctx, id); err != nil || tell != "" {
		return "", verdict{state: Stuck, note: "its worktree is not on its branch", tell: tell}, err
	}

	left, ahead, err := r.unlanded(ctx, id)
	if err != nil || left == "" {
		return ahead, verdict{}, err
	}

	return ahead, verdict{state: Stuck, note: "it left changes that are not committed", tell: "Your worktree holds " +
		"changes that are not committed. Commit those that belong to your work, and delete the rest. If you need the " +
		"developer first, ask with the AskUserQuestion tool.\n\n" + left}, nil
}

// empty is the verdict on a job whose branch holds nothing that main lacks.
func (r *Repo) empty(ctx context.Context, j *Job, said string) (verdict, error) {
	// A kiln that was killed right after it moved main could not say so. The developer may have merged the work too.
	if j.Passed != j.Landed {
		if _, err := git(ctx, r.Top, "merge-base", "--is-ancestor", j.Passed, trunkRef); err == nil {
			commits, err := r.between(ctx, j.Base, j.Passed)
			return verdict{state: Landed, said: said, landed: j.Passed, commits: commits}, err
		}

		if _, err := git(ctx, r.Top, "merge-base", "--is-ancestor", j.Work, trunkRef); err == nil {
			commits, err := r.merged(ctx, j)
			return verdict{state: Landed, said: said, landed: j.Passed, commits: commits}, err
		}
	}

	return verdict{state: Asks, said: said}, nil
}

// finish decides what becomes of a job whose session ended its turn with the words said. It returns what the session
// must do next, or "" where its turn may end.
func (r *Repo) finish(ctx context.Context, id, said string) (tell string, err error) {
	c, err := r.Config(ctx)
	if err != nil {
		return "", err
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
		left, ahead, err := r.unlanded(ctx, id)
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

	prompts := j.Prompts
	v, err := r.judge(ctx, j, said)
	if err != nil {
		v = verdict{state: Stuck, note: quoted("kiln could not go on with its work", err)}
	}

	head, err := git(ctx, r.Tree(id), "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}

	err = r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err != nil {
			return err
		}

		// A session that heard this before, and committed nothing since, will not do it. The developer has to step in.
		told := fmt.Sprintf("%s %v at %s", v.note, v.read, head)
		if v.tell != "" && j.Rounds < c.Rounds && j.Told != told {
			tell, j.Told = v.tell, told
			j.Rounds++
			maps.Copy(j.Read, v.read)
			b.log(Event{What: Refused, Job: id, From: j.From, Note: v.note})
			return nil
		}

		j.Held, j.Accepted = v.held, "" // an accept lasts only while the session repairs the work
		if v.landed != "" {
			j.Landed, j.Commits = v.landed, append(j.Commits, v.commits...)
		}

		if v.landed != "" || v.state == Asks {
			j.Reviewed = false // what the session does after this is new work, and needs a review of its own
		}

		switch {
		case j.Prompts != prompts && v.landed != "":
			// The developer gave the session more to do while its work landed. The job goes on.
			b.log(Event{What: string(Landed), Job: id, From: j.From, Note: v.said, Commits: j.Commits})
		case j.Prompts != prompts:
		case v.state == Landed && v.landed == "":
			j.State, j.Note, j.Said, j.Changed = Landed, v.note, v.said, time.Now() // another kiln landed it
		default:
			b.to(j, v.state, v.note, v.said)
		}

		return nil
	})

	return tell, err
}

// forward moves main to the commit head once, in the checkout dir that holds main, or else in none. git refuses where
// main holds a commit that head lacks.
func (r *Repo) forward(ctx context.Context, head string) (dir string, err error) {
	list, err := gitNow(ctx, r.Top, "worktree", "list", "--porcelain")
	if err != nil {
		return r.Top, err
	}

	args, dir := []string{"fetch", "--quiet", ".", head + ":" + trunkRef}, r.Top
	for tree := range strings.SplitSeq(list, "\n\n") {
		if lines := strings.Split(tree, "\n"); slices.Contains(lines, "branch "+trunkRef) {
			dir = strings.TrimPrefix(lines[0], "worktree ")
			// By default, git writes over a file that it ignores.
			args = []string{"merge", "--quiet", "--ff-only", "--no-autostash", "--no-overwrite-ignore", head}
		}
	}

	_, err = gitNow(ctx, dir, args...)
	return dir, err
}

// gate runs the project's commands on a job's worktree. It returns what the first one to fail printed, or "".
func (r *Repo) gate(ctx context.Context, c Config, j *Job) (failure string, err error) {
	ctx, cancel := context.WithTimeout(ctx, gateTime)
	defer cancel()

	start, what := time.Now(), Passed
	for _, command := range c.Gate {
		var out bytes.Buffer
		err := script(ctx, r.Tree(j.ID), command, &out, &out)
		if errors.Is(err, context.Canceled) {
			return "", err
		}

		if err != nil {
			what = Refused
			failure = fmt.Sprintf("The gate failed: %s, %v.", span(command), err)
			log := r.path("gate-" + strings.ReplaceAll(j.ID, "/", "-") + ".log")
			if err := os.WriteFile(log, out.Bytes(), 0o600); err != nil {
				return "", err
			}

			failure += fmt.Sprintf(" All it printed is in %s. The end of it:\n\n%s", span(log), tail(out.String(), 80))
			break
		}
	}

	return failure, r.update(ctx, func(b *book) error {
		b.log(Event{What: what, Job: j.ID, From: j.From, Seconds: time.Since(start).Seconds()})
		return nil
	})
}

// judge takes a job's work as far towards main as it gets. Each step that fails says what the session has to do.
func (r *Repo) judge(ctx context.Context, j *Job, said string) (verdict, error) {
	ahead, v, err := r.committed(ctx, j.ID)
	if err != nil || v.tell != "" {
		return v, err
	}

	if ahead == "" {
		return r.empty(ctx, j, said)
	}

	if j.Spec {
		if built, err := r.built(ctx, j.ID); err != nil || !built {
			return verdict{state: Asks, said: said}, err
		}
	}

	c, m, err := r.rules(ctx, j)
	if err != nil {
		return verdict{}, err
	}

	if j.owesReview(c, m) {
		return verdict{state: Stuck, note: "no review of its work ran", tell: "This work has not landed, since `" +
			c.Review + "` has not run on it. The developer asks for that review in .kiln/kiln.json."}, nil
	}

	unlock, err := r.claim(ctx, "land.lock", "the landing of "+j.ID)
	if err != nil {
		return verdict{}, err
	}

	defer unlock()

	// Another kiln may have landed the work meanwhile, as where the developer accepts it twice.
	b, err := r.read()
	if err != nil {
		return verdict{}, err
	}

	if j, err = b.job(j.ID); err != nil {
		return verdict{}, err
	}

	if err := r.unstrike(ctx, j); err != nil {
		return verdict{}, err // a kiln that was killed left it there
	}

	if _, ahead, err := r.unlanded(ctx, j.ID); err != nil {
		return verdict{}, err
	} else if ahead == "" && j.Landed != "" {
		return verdict{state: Landed, said: said}, nil
	}

	// The developer may commit to main while the work passes, and then it has to pass once more.
	for {
		if v, err := r.try(ctx, j); err != nil || v.state != "" {
			v.said = said
			return v, err
		}
	}
}

// land moves main to a job's commit head. It does not where main holds a commit that head lacks. refused says why main
// cannot move, such as for a change in its checkout that is not committed.
func (r *Repo) land(ctx context.Context, head string) (landed bool, refused string, err error) {
	var dir string
	failed := patiently(ctx, func() (err error) {
		// A merge that is cut off leaves half of its files behind.
		dir, err = r.forward(context.WithoutCancel(ctx), head)
		return err
	})
	if failed == nil {
		return true, "", nil
	}

	if behind, err := git(ctx, r.Top, "rev-list", "-1", head+".."+trunkRef); err != nil || behind != "" {
		return false, "", err
	}

	return false, quoted("Its work passed, and cannot land in "+span(dir), failed), nil
}

// left lists what a job's worktree holds that is not committed. The developer's git may be set to hide new files.
func (r *Repo) left(ctx context.Context, id string) (string, error) {
	return git(ctx, r.Tree(id), "status", "--porcelain", "--untracked-files=normal")
}

// merged sees to work that the developer merged themselves. It deletes the spec or the report that kiln would have
// deleted with it, unless that changed since. It returns what main has got.
func (r *Repo) merged(ctx context.Context, j *Job) ([]string, error) {
	landed, err := r.between(ctx, j.Base, j.Work)
	if err != nil || j.Source() == "" {
		return landed, err
	}

	unlock, err := r.claim(ctx, "land.lock", "the landing of "+j.ID)
	if err != nil {
		return nil, err
	}

	defer unlock()

	var is []string
	for _, commit := range []string{trunkRef, j.Base, j.Work, j.Passed} {
		version, err := r.version(ctx, commit, j.Source())
		if err != nil {
			return nil, err
		}

		is = append(is, version)
	}

	if is[0] == "" || is[3] != "" || !slices.Contains(is[1:3], is[0]) {
		return landed, nil
	}

	_, err = r.discard(ctx, j, j.Source(), is[0], "docs: delete what is done")
	if errors.Is(err, errUnread) {
		return landed, nil
	}

	if err != nil {
		return nil, err
	}

	head, err := git(ctx, r.Tree(j.ID), "rev-parse", "HEAD")
	return append(landed, head), err
}

// pass runs the gate and the monitor's check on a job's work. It returns what the session has to do, or "".
func (r *Repo) pass(ctx context.Context, c Config, m Monitor, j *Job) (tell string, err error) {
	failure, err := r.gate(ctx, c, j)
	if err != nil {
		return "", err
	}

	if left, err := r.left(ctx, j.ID); err != nil {
		return "", err
	} else if failure == "" && left != "" {
		failure = "The gate passed, and left changes that are not committed. Main would lack them. Commit those that " +
			"belong to your work, and have git ignore the rest.\n\n" + left
	}

	if failure == "" && m.Check != "" && m.Recheck {
		failure = r.recheck(ctx, j, m)
	}

	if failure != "" {
		failure += "\n\nSee to that, commit, and finish again."
	}

	return failure, nil
}

// rebase puts a job's work on a commit of main. It returns the files in which the two conflict. It keeps a commit whose
// change main has already, since that one's message still says what the work settles.
func (r *Repo) rebase(ctx context.Context, id, on string) (conflicts string, err error) {
	tree := r.Tree(id)
	var files []string
	err = patiently(ctx, func() error {
		_, err := gitNow(ctx, tree, "rebase", "--quiet", "--no-autostash", "--reapply-cherry-picks", "--empty=keep", on)
		if err == nil {
			return nil
		}

		// A lock may stop a rebase halfway too, and the next try has to find the worktree as this one did.
		files, _ = gitList(ctx, tree, []string{"diff", "--name-only", "--diff-filter=U"})
		_, back := git(ctx, tree, "rebase", "--abort")
		if back == nil {
			// Where the branch is locked, the abort does well and leaves the worktree off it. A rebase starts only
			// without changes, so this overwrites none.
			_, back = git(ctx, tree, "checkout", "--quiet", "--force", "kiln/"+id, "--")
		}

		if back != nil {
			files = nil // the session cannot start a rebase of its own
		}

		return errors.Join(err, back)
	})
	if err != nil && len(files) == 0 {
		return "", err // such as a commit that could not be signed
	}

	if err != nil {
		return strings.Join(files, ", "), nil
	}

	return "", nil
}

// recheck says what the monitor's check still finds in a job's work, or "".
func (r *Repo) recheck(ctx context.Context, j *Job, m Monitor) string {
	items, err := m.look(ctx, r.Tree(j.ID), "")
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

// settled names what a job's work settles: each report that its commits name as fixed, and the spec that it built. Main
// may hold no such file. tip is the commit of main that the work is to stand on.
func (r *Repo) settled(ctx context.Context, j *Job, tip string) ([]string, error) {
	said, err := git(ctx, r.Tree(j.ID), "log", "--format=%B", tip+"..HEAD")
	if err != nil {
		return nil, err
	}

	files := report.FindAllString(strings.Join(fixes.FindAllString(said, -1), "\n"), -1)
	if j.Spec {
		files = append(files, j.Source())
	}

	slices.Sort(files)
	return slices.Compact(files), nil
}

// strike deletes the files that a job's work settles, so that main never holds one beside the finished work. work is
// the session's last commit. It returns the commit that main is to get.
func (r *Repo) strike(ctx context.Context, j *Job, work string, files []string) (head string, err error) {
	tree := r.Tree(j.ID)
	if work == j.Work {
		// The same work has passed already, as when the developer accepts it, and need not pass again.
		if _, err := git(ctx, tree, "reset", "--quiet", "--keep", j.Passed); err == nil {
			return j.Passed, nil
		}
	}

	if len(files) == 0 {
		return work, nil
	}

	why := "docs(bugs): delete what is fixed"
	if j.Spec {
		why = "docs(" + j.From + "): delete the spec, whose work is done"
	}

	there, err := gitList(ctx, tree, []string{"ls-files"}, files...)
	if err != nil || len(there) == 0 {
		return work, err
	}

	if err := r.without(ctx, tree, there, why); err != nil {
		return "", err
	}

	if j.Struck, err = git(ctx, tree, "rev-parse", "HEAD"); err != nil {
		return "", err
	}

	return j.Struck, r.update(ctx, func(b *book) error {
		kept, err := b.job(j.ID)
		if err == nil {
			kept.Struck = j.Struck
		}

		return err
	})
}

// try has a job's work pass on main as it is now, and lands it. The verdict has no state where main moved meanwhile.
func (r *Repo) try(ctx context.Context, j *Job) (v verdict, err error) {
	// Main may hold other rules by now, since both the wait for the lock and a gate take their time.
	c, m, err := r.rules(ctx, j)
	if err != nil {
		return v, err
	}

	covered, err := r.covered(ctx, c, m, j)
	if err != nil {
		return v, err
	}

	tree := r.Tree(j.ID)
	base, err := r.tip(ctx)
	if err != nil {
		return v, err
	}

	files, err := r.settled(ctx, j, base)
	if err != nil {
		return v, err
	}

	if v, err := r.unread(ctx, j, base, files); err != nil || v.tell != "" {
		return v, err
	}

	if conflicts, err := r.rebase(ctx, j.ID, base); err != nil || conflicts != "" {
		return verdict{state: Stuck, note: "its work conflicts with main", tell: "Main moved, and your work " +
			"conflicts with it. Run `git rebase main`, and resolve the conflicts so that both changes keep their " +
			"purpose. The files: " + conflicts}, err
	}

	work, err := git(ctx, tree, "rev-parse", "HEAD")
	if err != nil {
		return v, err
	}

	head, err := r.strike(ctx, j, work, files)
	if err != nil {
		return v, err
	}

	defer func() { err = errors.Join(err, r.unstrike(ctx, j)) }()

	if head != j.Passed {
		if tell, err := r.pass(ctx, c, m, j); err != nil || tell != "" {
			note, _, _ := strings.Cut(tell, "\n")
			return verdict{state: Stuck, note: note, tell: tell}, err
		}
	}

	j.Base, j.Work, j.Passed = base, work, head
	err = r.update(ctx, func(b *book) error {
		kept, err := b.job(j.ID)
		if err == nil {
			kept.Base, kept.Work, kept.Passed = base, work, head
			if kept.Accepted == "" { // the developer said more while the gate ran
				j.Accepted, covered = "", false
			}
		}

		return err
	})
	if err != nil {
		return v, err
	}

	g, err := r.guard(ctx, c, m, j)
	if err != nil {
		return v, err
	}

	if g.sum != "" && !covered && g.sum != j.Accepted {
		return verdict{state: Ready, note: g.why(j.Accepted != ""), held: g.sum}, nil
	}

	j.Accepted = g.sum // main may still move, and the developer has said enough
	landed, refused, err := r.land(ctx, head)
	if err != nil || refused != "" {
		return verdict{state: Ready, note: refused, held: g.sum}, err
	}

	if !landed {
		return v, nil
	}

	commits, err := r.between(ctx, base, head)
	return verdict{state: Landed, landed: head, commits: commits}, err
}

// unlanded is what would go with a job's worktree and its branch: changes that are not committed, and commits that main
// lacks.
func (r *Repo) unlanded(ctx context.Context, id string) (left, ahead string, err error) {
	if left, err = r.left(ctx, id); err != nil {
		return "", "", err
	}

	ahead, err = git(ctx, r.Tree(id), "rev-list", "HEAD", ref(id), "^"+trunkRef)
	return left, ahead, err
}

// unread has the session read each of the files that main holds in another version than it read, or than its branch
// holds. Without that, kiln would delete a spec that nobody built, or a bug that nobody fixed.
func (r *Repo) unread(ctx context.Context, j *Job, tip string, files []string) (verdict, error) {
	if len(files) == 0 {
		return verdict{}, nil
	}

	now, err := r.versions(ctx, tip, files...)
	if err != nil {
		return verdict{}, err
	}

	from, err := git(ctx, r.Tree(j.ID), "merge-base", "HEAD", tip)
	if err != nil {
		return verdict{}, err
	}

	was, err := r.versions(ctx, from, files...)
	if err != nil {
		return verdict{}, err
	}

	maps.DeleteFunc(now, func(file, is string) bool { return is == was[file] && is == j.Read[file] })
	if len(now) == 0 {
		return verdict{}, nil
	}

	names := slices.Sorted(maps.Keys(now))
	return verdict{state: Stuck, note: "it has not read what main holds of " + strings.Join(names, ", "), read: now,
		tell: reread(names...)}, nil
}

// unstrike gives the session's branch back as the session left it, unless its work landed. The session may still need
// the spec. A commit that it made meanwhile stays.
func (r *Repo) unstrike(ctx context.Context, j *Job) error {
	if j.Struck == "" {
		return nil
	}

	ctx, tree := context.WithoutCancel(ctx), r.Tree(j.ID)
	if on, err := git(ctx, tree, "rev-parse", "HEAD"); err != nil || on != j.Struck {
		return err
	}

	if _, err := git(ctx, tree, "merge-base", "--is-ancestor", j.Struck, trunkRef); err == nil {
		return nil
	}

	_, err := git(ctx, tree, "reset", "--quiet", "--keep", j.Struck+"^")
	return err
}

// without commits the end of some files in a worktree. The commit says why, and how to print them.
func (r *Repo) without(ctx context.Context, tree string, files []string, why string) error {
	tip, err := git(ctx, tree, "rev-parse", "HEAD")
	if err != nil {
		return err
	}

	_, err = git(ctx, tree, append([]string{"--literal-pathspecs", "rm", "--quiet", "--"}, files...)...)
	if err != nil {
		return err
	}

	why += "\n\nTo print what it held:\n"
	for _, file := range files {
		why += fmt.Sprintf("\ngit show %.12s:%s", tip, file)
	}

	// --no-verify, since the project's hooks check code, and this only deletes Markdown.
	if _, err = git(ctx, tree, "commit", "--quiet", "--no-verify", "-m", why); err != nil {
		_, back := git(context.WithoutCancel(ctx), tree,
			append([]string{"--literal-pathspecs", "checkout", "--quiet", "HEAD", "--"}, files...)...)
		return errors.Join(err, back)
	}

	return nil
}
