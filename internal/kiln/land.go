package kiln

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// gateID names the checkout in which kiln has work pass, as an ID names the worktree of a job. Only the kiln that holds
// land.lock works there. It stays from one gate to the next, with the files that git ignores.
const gateID = ".gate"

// errEnded is why kiln stops on the way to main: the developer said more to the session, or dropped the job.
var errEnded = errors.New("the work is no longer on its way to main")

// Land goes on with a landing, unless another kiln is at it. It is for a process of its own, which outlives the board
// and the terminal. What the session has to do goes to its tab.
func (r *Repo) Land(ctx context.Context, id string) error {
	unlock, err := r.tryClaim(ctx, landing(id), "the landing of "+id)
	if err != nil || unlock == nil {
		return err
	}

	defer unlock()

	was, err := r.Job(id)
	if err != nil {
		return err
	}

	tell, err := r.bring(ctx, id)
	if err != nil {
		return err
	}

	if tell != "" {
		return r.demand(ctx, &was, tell)
	}

	j, err := r.Job(id)
	if err != nil || j.State == Working {
		return err
	}

	return r.soon(&j)
}

// bring takes the work in a job's Lands to main, if there is any, or finds what keeps it from there. It goes by the
// book, so it goes on where a kiln was killed. It returns what the session has to do, or "". The caller holds the lock
// that [landing] names.
func (r *Repo) bring(ctx context.Context, id string) (tell string, err error) {
	j, err := r.Job(id)
	if err != nil || !j.landing() {
		return "", err
	}

	work, said := j.Lands, j.Said

	during, stop := context.WithCancel(ctx)
	defer stop()

	go func() {
		// The gate may take an hour, and nobody waits for it once the developer said more.
		for during.Err() == nil {
			if now, err := r.read(); err == nil && (now.Jobs[id] == nil || !now.Jobs[id].lands(work)) {
				stop()
			}

			select {
			case <-during.Done():
			case <-time.After(300 * time.Millisecond):
			}
		}
	}()

	v, err := r.land(during, &j)
	switch {
	case ctx.Err() != nil && v.landed == "":
		return "", ctx.Err() // the job's Lands stays, and another kiln goes on
	case errors.Is(err, errEnded), during.Err() != nil && v.landed == "":
		return "", nil
	case err != nil:
		v = verdict{state: Stuck, note: quoted("kiln could not go on with its work", err)}
	default:
		v.said = said
	}

	return r.decide(context.WithoutCancel(ctx), id, v, work, j.Prompts, true)
}

// busy is whether a kiln is at the landing of a job.
func (r *Repo) busy(id string) (bool, error) {
	f, err := os.OpenFile(r.path(landing(id)), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}

	defer f.Close()

	err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return true, nil
	}

	return false, err
}

// commit makes a commit of a tree on a parent, with no checkout. It takes its author and its message from others, the
// oldest first, or has the message why where there are none.
func (r *Repo) commit(ctx context.Context, tree, parent, why string, of ...string) (string, error) {
	var (
		author   []string
		messages []string
	)

	for _, commit := range of {
		about, err := git(ctx, r.Top, "show", "--no-patch", "--no-show-signature", "--date=raw",
			"--format=%an%n%ae%n%ad%n%B", commit)
		if err != nil {
			return "", err
		}

		lines := strings.SplitN(about, "\n", 4)
		if len(lines) < 4 {
			return "", fmt.Errorf("git shows the commit %s as %q", commit, about)
		}

		author = []string{"GIT_AUTHOR_NAME=" + lines[0], "GIT_AUTHOR_EMAIL=" + lines[1], "GIT_AUTHOR_DATE=" + lines[2]}
		messages = append(messages, strings.TrimSpace(lines[3]))
	}

	if len(messages) > 0 {
		why = strings.Join(messages, "\n\n")
	}

	args := []string{"commit-tree", tree, "-p", parent, "-F", "-"}
	// Unlike git commit, this command goes by no setting.
	if sign, err := git(ctx, r.Top, "config", "--type=bool", "--get", "commit.gpgsign"); err == nil && sign == "true" {
		args = append(args, "-S")
	}

	cmd := gitCommand(ctx, r.Top, args...)
	cmd.Env, cmd.Stdin = append(cmd.Env, author...), strings.NewReader(why+"\n")

	return runGit(cmd)
}

// discardBuilt has a spec go from main whose build the developer merged themselves, unless the spec changed since. v is
// the verdict on that merge. The caller holds land.lock.
func (r *Repo) discardBuilt(ctx context.Context, j *Job, v verdict) (verdict, error) {
	var is []string

	for _, commit := range []string{trunkRef, j.Base, j.Work} {
		version, err := r.version(ctx, commit, j.Source())
		if err != nil {
			return verdict{}, err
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
		return verdict{}, err
	}

	merge := v.landed
	if v.landed, err = r.tip(ctx); err == nil && v.landed != merge {
		v.commits = append(v.commits, v.landed)
	}

	return v, err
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

	// A merge that is cut off leaves half of its files behind. In a group of its own, it outlives what ends kiln's.
	cmd := gitCommand(context.WithoutCancel(ctx), dir, args...)
	cmd.SysProcAttr = &unix.SysProcAttr{Setpgid: true}
	_, err = runGit(cmd)

	return dir, err
}

// gate runs the project's commands in kiln's checkout. It returns what the first one to fail printed, or "".
func (r *Repo) gate(ctx context.Context, c Config, j *Job) (failure string, err error) {
	ctx, cancel := context.WithTimeout(ctx, gateTime)
	defer cancel()

	start, what := time.Now(), Passed

	for _, command := range c.Gate {
		var out bytes.Buffer

		err := script(ctx, r.Tree(gateID), command, &out, &out)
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

	return failure, r.update(context.WithoutCancel(ctx), func(b *book) error {
		e := j.event(what, "")
		e.Seconds = time.Since(start).Seconds()
		b.log(e)

		return nil
	})
}

// hasChangedSince is whether a session's work up to a commit differs from its work up to an earlier one, in more than
// specs and reports. It does not where the session only put that on a newer main.
func (r *Repo) hasChangedSince(ctx context.Context, work, earlier string) (bool, error) {
	if work == earlier {
		return false, nil
	}

	fork, err := git(ctx, r.Top, "merge-base", work, trunkRef)
	if err != nil {
		return false, err
	}

	// A file in which the two conflict holds git's marks in that tree, so it differs from what the session made of it.
	tree, _, err := r.merge(ctx, "", earlier, fork)
	if err != nil {
		return false, err
	}

	return r.differs(ctx, tree, work)
}

// land takes the work in a job's Lands as far towards main as it gets, one job at a time.
func (r *Repo) land(ctx context.Context, j *Job) (verdict, error) {
	unlock, err := r.claim(ctx, "land.lock", "the landing of "+j.ID)
	if err != nil {
		return verdict{}, err
	}

	defer unlock()

	// The developer may commit to main while the work passes, and then it has to pass once more.
	for {
		if v, err := r.try(ctx, j); err != nil || v.state != "" {
			return v, err
		}
	}
}

// landed is the verdict on a job's work that came to main as it passed.
func (r *Repo) landed(ctx context.Context, j *Job) (v verdict, err error) {
	v = verdict{state: Landed, landed: j.Passed, root: r.root(ctx, j, j.Work, j.Base)}
	if v.commits, err = r.between(ctx, j.Base, j.Passed); err == nil {
		v.settled, err = r.settledBy(ctx, j, j.Passed)
	}

	return v, err
}

// merge is what git makes of two commits, with no checkout. from is what both came from, or "" where git is to find
// that. It returns the files in which they conflict, and then the tree holds git's marks.
func (r *Repo) merge(ctx context.Context, from, ours, theirs string) (tree string, conflicts []string, err error) {
	args := []string{"merge-tree", "--write-tree", "-z", "--name-only", "--no-messages"}
	if from != "" {
		args = append(args, "--merge-base="+from)
	}

	var out, failed bytes.Buffer

	cmd := gitCommand(ctx, r.Top, append(args, ours, theirs)...)
	cmd.Stdout, cmd.Stderr = &out, &failed
	err = cmd.Run()
	tree, files, _ := strings.Cut(out.String(), "\x00")

	exit := new(exec.ExitError)
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return tree, strings.FieldsFunc(files, func(c rune) bool { return c == 0 }), nil
	case errors.As(err, &exit) && exit.ExitCode() == 129: // it does not know an option
		return "", nil, errors.New("kiln needs git 2.45 or newer. This one is too old to merge without a checkout")
	case err != nil:
		return "", nil, fmt.Errorf("git merge-tree: %w: %s", err, strings.TrimSpace(failed.String()))
	}

	return tree, nil, nil
}

// merged is the verdict on a job's work that passed, and that the developer merged themselves.
func (r *Repo) merged(ctx context.Context, j *Job) (v verdict, err error) {
	v = verdict{state: Landed, root: r.root(ctx, j, j.Work, j.Base)}
	if v.landed, err = r.tip(ctx); err != nil {
		return verdict{}, err
	}

	if v.commits, err = r.between(ctx, j.Base, j.Work); err == nil {
		v.settled, err = r.settledBy(ctx, j, j.Work)
	}

	return v, err
}

// move has main take the commit head. It does not where main holds a commit that head lacks. refused says why main
// cannot move, such as for a change in its checkout that is not committed.
func (r *Repo) move(ctx context.Context, head string) (moved bool, refused string, err error) {
	var dir string

	failed := patiently(ctx, func() (err error) {
		dir, err = r.forward(ctx, head)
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

// news is whether main lacks some of the work up to a commit of the session. Once some of it landed, that is where the
// session changed something since. Its own commits are then still not the ones that main got.
func (r *Repo) news(ctx context.Context, j *Job, work string) (bool, error) {
	if j.Took == "" {
		ahead, err := git(ctx, r.Top, "rev-list", "-1", work, "^"+trunkRef)
		return ahead != "", err
	}

	if work == j.Took {
		return false, nil
	}

	from, err := r.since(ctx, j, work, trunkRef)
	if err != nil {
		return false, err
	}

	trees, err := git(ctx, r.Top, "rev-parse", from+"^{tree}", work+"^{tree}")
	was, is, _ := strings.Cut(trees, "\n")

	return was != is, err
}

// noteUnrecordedLanding notes work of a job that is on main already, as [Repo.unrecorded] finds it. The session has
// work after that by now, since a person told it more.
func (r *Repo) noteUnrecordedLanding(ctx context.Context, j *Job) error {
	if j.Work == j.Took {
		return nil
	}

	v, err := r.unrecorded(ctx, j)
	if err != nil || v.landed == "" {
		return err
	}

	return r.update(ctx, func(b *book) error {
		is := b.Jobs[j.ID]
		if is == nil || !is.lands(j.Lands) {
			return errEnded
		}

		is.recordLanding(v, j.Work)
		*j = *is

		return nil
	})
}

// onto puts what a job's work changed since from on a commit of main. It returns the last commit there, or the files
// in which the two conflict.
//
// The session's own commits go to main where they come to the same as one merge of all of its work. They do not where
// it changed a commit that landed, or merged main and resolved a conflict there. Then all goes in one commit.
func (r *Repo) onto(ctx context.Context, j *Job, from, work, base string) (head string, conflicts []string, err error) {
	want, conflicts, err := r.merge(ctx, from, base, work)
	if err != nil || len(conflicts) > 0 {
		return "", conflicts, err
	}

	since := []string{work, "^" + base}

	merges, err := git(ctx, r.Top, append([]string{"rev-list", "-1", "--merges"}, since...)...)
	if err != nil {
		return "", nil, err
	}

	is, err := r.tree(ctx, work)
	if err != nil {
		return "", nil, err
	}

	if is == want && merges == "" && r.within(ctx, base, work) {
		return work, nil, nil // it stands there already
	}

	if j.Took != "" {
		since = append(since, "^"+j.Took)
	}

	list, err := git(ctx, r.Top, append([]string{"rev-list", "--reverse", "--topo-order", "--no-merges"}, since...)...)
	if err != nil {
		return "", nil, err
	}

	commits := strings.Fields(list)

	head, got, err := r.pick(ctx, base, commits)
	if err != nil || got == want {
		return head, nil, err
	}

	head, err = r.commit(ctx, want, base, "revert("+j.From+"): take back a part of what landed", commits...)

	return head, nil, err
}

// pass runs the gate and the monitor's check in kiln's checkout, which holds the work. It returns what the session has
// to do, or "".
func (r *Repo) pass(ctx context.Context, c Config, m Monitor, j *Job) (tell string, err error) {
	failure, err := r.gate(ctx, c, j)
	if err != nil {
		return "", err
	}

	if left, err := r.left(ctx, gateID); err != nil {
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

// pick makes each of some commits anew, one on the other, and the first on base. It leaves out those that change
// nothing there. It returns the last one, and its tree. That is "" where one of them conflicts.
func (r *Repo) pick(ctx context.Context, base string, commits []string) (head, tree string, err error) {
	if tree, err = r.tree(ctx, base); err != nil {
		return "", "", err
	}

	head = base
	for _, commit := range commits {
		next, conflicts, err := r.merge(ctx, commit+"^", head, commit)
		if err != nil {
			return "", "", err
		}

		if len(conflicts) > 0 {
			return "", "", nil
		}

		if next == tree {
			continue
		}

		if head, err = r.commit(ctx, next, head, "", commit); err != nil {
			return "", "", err
		}

		tree = next
	}

	return head, tree, nil
}

// rebase is the command by which a session puts its work on main. What landed of it already stays out of that.
func (r *Repo) rebase(ctx context.Context, j *Job, work string) string {
	if j.Took != "" && r.within(ctx, j.Took, work) && !r.within(ctx, j.Landed, work) {
		return fmt.Sprintf("git rebase --onto main %.12s", j.Took)
	}

	return "git rebase main"
}

// resume has each landing go on that no kiln is at, such as where one was killed. A process of its own does that.
func (r *Repo) resume(b *book) error {
	var failed []error

	for id, j := range b.Jobs {
		if !j.landing() {
			continue
		}

		if busy, err := r.busy(id); err != nil || busy {
			failed = append(failed, err)
			continue
		}

		failed = append(failed, r.detach("land", id))
	}

	return errors.Join(failed...)
}

// rewrites is whether a session changed the commits themselves of which some landed, as by git commit --amend. It did
// not where it started anew from an older main, and what landed must then stay there.
func (r *Repo) rewrites(ctx context.Context, j *Job, work string) (bool, error) {
	if !r.within(ctx, j.Root, work) {
		return false, nil
	}

	if work != j.Root && r.within(ctx, work, j.Took) {
		return true, nil // it dropped the last of them
	}

	fork, err := git(ctx, r.Top, "merge-base", j.Took, work)
	if err != nil {
		return false, err
	}

	if !r.within(ctx, fork, trunkRef) {
		return true, nil // it still stands on a commit of its own that landed in another form
	}

	// git keeps who wrote a commit, and when, as it amends it or puts it elsewhere.
	var wrote [2][]string

	for i, tip := range []string{j.Took, work} {
		out, err := git(ctx, r.Top, "log", "--format=%at %ae", fork+".."+tip)
		if err != nil {
			return false, err
		}

		wrote[i] = strings.Split(out, "\n")
	}

	for _, stamp := range wrote[1] {
		if stamp != "" && slices.Contains(wrote[0], stamp) {
			return true, nil
		}
	}

	// All of it may be in a new commit. That holds some file as it landed.
	landed, err := gitList(ctx, r.Top, changes(fork, j.Took, "--name-only", "--no-renames"))
	if err != nil {
		return false, err
	}

	differs, err := gitList(ctx, r.Top, changes(j.Took, work, "--name-only", "--no-renames"))

	return slices.ContainsFunc(landed, func(file string) bool { return !slices.Contains(differs, file) }), err
}

// root is the job's Root once its work up to a commit landed on base. What the session adds to work that landed stands
// where that did, though main may have got the very commits of it.
func (r *Repo) root(ctx context.Context, j *Job, work, base string) string {
	fork, err := git(ctx, r.Top, "merge-base", work, base)
	if err != nil || j.Took != "" && r.within(ctx, fork, j.Took) {
		return j.Root
	}

	return fork
}

// settled names the files that go from main with a job's work: each report that the session deleted, and the spec that
// it built. from is what the work started from.
func (r *Repo) settled(ctx context.Context, j *Job, from, work string) ([]string, error) {
	files, err := gitList(ctx, r.Top, changes(from, work, "--name-only", "--no-renames", "--diff-filter=D"), reports)
	if j.Spec {
		files = append(files, j.Source())
	}

	return files, err
}

// settledBy is the job's Settled once main got its work up to a commit. It is "" where that work took no
// [Job.Source] from main, or where main holds one now.
func (r *Repo) settledBy(ctx context.Context, j *Job, work string) (string, error) {
	if j.Source() == "" {
		return "", nil
	}

	for commit, holds := range map[string]bool{j.Base: true, work: false, trunkRef: false} {
		if version, err := r.version(ctx, commit, j.Source()); err != nil || (version != "") != holds {
			return "", err
		}
	}

	return r.removal(ctx, trunkRef, j.Source())
}

// since is what a session's work up to a commit started from, as a commit or a tree. All that changed from there is
// what main, or a commit of it, has yet to get. For a job of which nothing landed, that is where its branch left main.
//
// A landing leaves the session's branch as it is. So what landed stands there in the session's own commits, and main
// may have lost it again since. It is no part of what is new.
func (r *Repo) since(ctx context.Context, j *Job, work, main string) (string, error) {
	fork, err := git(ctx, r.Top, "merge-base", work, main)
	if err != nil || j.Took == "" {
		return fork, err
	}

	if !r.within(ctx, j.Took, work) {
		if r.within(ctx, j.Landed, work) {
			return fork, nil // the session put its work on what landed
		}

		if rewrites, err := r.rewrites(ctx, j, work); err != nil || !rewrites {
			return fork, err
		}
	}

	// The session may have merged main since.
	tree, conflicts, err := r.merge(ctx, "", j.Took, fork)
	if err != nil || len(conflicts) > 0 {
		return fork, err
	}

	return tree, nil
}

// strike checks out a commit in kiln's checkout, and deletes the spec there that the job built. So main never holds
// that beside the finished work. It returns the commit that main is to get.
func (r *Repo) strike(ctx context.Context, j *Job, head string) (string, error) {
	tree, err := r.clean(ctx, gateID, head)
	if err != nil || !j.Spec {
		return head, err
	}

	if there, err := r.version(ctx, head, j.Source()); err != nil || there == "" {
		return head, err
	}

	why := "docs(" + j.From + "): delete the spec, whose work is done"
	if err := r.deleteFileAndCommit(ctx, tree, j.Source(), why); err != nil {
		return "", err
	}

	return git(ctx, tree, "rev-parse", "HEAD")
}

// tree is the ID of what a commit holds.
func (r *Repo) tree(ctx context.Context, commit string) (string, error) {
	return git(ctx, r.Top, "rev-parse", commit+"^{tree}")
}

// try has a job's work pass on main as it is now, and lands it. The verdict has no state where main moved meanwhile.
func (r *Repo) try(ctx context.Context, j *Job) (v verdict, err error) {
	work := j.Lands
	if work == j.Work {
		v, err := r.unrecorded(ctx, j)
		if err == nil && j.Spec && v.landed != "" && v.landed != j.Passed {
			return r.discardBuilt(ctx, j, v) // no kiln deleted the spec with that work
		}

		if err != nil || v.landed != "" {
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

	base, err := r.tip(ctx)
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

	if v, err := r.unread(ctx, j, base, files); err != nil || v.tell != "" {
		return v, err
	}

	// The same work has passed already, as when the developer accepts it, and need not pass again.
	if work != j.Work || base != j.Base {
		moved, conflicts, err := r.onto(ctx, j, from, work, base)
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

			return verdict{state: Stuck, note: "its work conflicts with main", tell: tell}, err
		}

		head, err := r.strike(ctx, j, moved)
		if err != nil {
			return v, err
		}

		if tell, err := r.pass(ctx, c, m, j); err != nil || tell != "" {
			note, _, _ := strings.Cut(tell, "\n")
			return verdict{state: Stuck, note: note, tell: tell}, err
		}

		j.Base, j.Work, j.Moved, j.Passed = base, work, moved, head
		// git deletes a commit that nothing leads to, and the work may wait for weeks.
		if _, err := git(ctx, r.Top, "update-ref", kept(j.ID), head); err != nil {
			return v, err
		}
	}

	if err := r.update(ctx, func(b *book) error { return b.passed(j, work) }); err != nil {
		return v, err
	}

	g, err := r.guard(ctx, c, m, j)
	if err != nil {
		return v, err
	}

	if !j.mayLand(g, workAccepted) {
		return verdict{state: Ready, note: g.why(j.accepted()), held: &g}, nil
	}

	j.carryAcceptTo(g)

	moved, refused, err := r.move(ctx, j.Passed)
	if err != nil || refused != "" {
		return verdict{state: Ready, note: refused, held: &g}, err
	}

	if !moved {
		return v, nil
	}

	return r.landed(context.WithoutCancel(ctx), j)
}

// unread has the session read each of the files that main holds in another version than it read, or than its branch
// holds. Without that, main would lose a spec that nobody built, or a bug that nobody fixed.
func (r *Repo) unread(ctx context.Context, j *Job, tip string, files []string) (verdict, error) {
	if len(files) == 0 {
		return verdict{}, nil
	}

	now, err := r.versions(ctx, tip, files...)
	if err != nil {
		return verdict{}, err
	}

	from, err := git(ctx, r.Top, "merge-base", j.Lands, tip)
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
		tell: reread(r.rebase(ctx, j, j.Lands), names...)}, nil
}

// unrecorded is the verdict on a job's work that passed, and that main holds though the book may not say so. A kiln may
// have been killed right after it moved main, or the developer merged the work. It is the zero value where main lacks
// that work.
func (r *Repo) unrecorded(ctx context.Context, j *Job) (verdict, error) {
	switch {
	case r.within(ctx, j.Passed, trunkRef):
		return r.landed(ctx, j)
	case r.within(ctx, j.Work, trunkRef):
		return r.merged(ctx, j)
	}

	return verdict{}, nil
}

// within is whether a commit is another, or one before it. It is not where git knows no such commit.
func (r *Repo) within(ctx context.Context, commit, of string) bool {
	if commit == "" {
		return false
	}

	_, err := git(ctx, r.Top, "merge-base", "--is-ancestor", commit, of)

	return err == nil
}

// kept is the ref that keeps the commit of a job that last passed. git would take kiln/<id> for one in refs/kiln.
func kept(id string) string { return "refs/kiln-passed/" + id }

// landing is the lock that a kiln holds while it is at the landing of a job, or judges a turn of its session.
func landing(id string) string { return "land-" + id + ".lock" }
