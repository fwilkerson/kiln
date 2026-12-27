package kiln

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	tell   string
	commit string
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
func (r *Repo) empty(ctx context.Context, j *Job, said string) verdict {
	if j.Commit != "" {
		return verdict{state: Landed, said: said, commit: j.Commit}
	}

	// A kiln that was killed right after it moved main could not say so. The developer may have merged the work too.
	if j.Passed != "" {
		if _, err := git(ctx, r.Top, "merge-base", "--is-ancestor", j.Passed, trunkRef); err == nil {
			return verdict{state: Landed, said: said, commit: j.Passed}
		}
	}

	return verdict{state: Asks, said: said}
}

// finish decides what becomes of a job whose session ended its turn with the words said. It returns what the session
// must do next, or "" where its turn may end. accepted is true once the developer accepted the work.
func (r *Repo) finish(ctx context.Context, id, said string, accepted bool) (tell string, err error) {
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

	if j.State == Done {
		// A session that commits after kiln done has work to land after all.
		if left, ahead, err := r.unlanded(ctx, id); err != nil || left+ahead == "" {
			return "", err
		}
	}

	prompts := j.Prompts
	v, err := r.judge(ctx, j, said, accepted)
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
		told := v.note + " at " + head
		if v.tell != "" && j.Rounds < c.Rounds && j.Told != told {
			tell, j.Told = v.tell, told
			j.Rounds++
			b.log(Event{What: Refused, Job: id, From: j.From, Note: v.note})
			return nil
		}

		landed := v.commit != "" && v.commit != j.Commit
		if landed {
			// What the session does after this is new work, and needs a review of its own.
			j.Commit, j.Reviewed = v.commit, false
		}

		switch {
		case j.Prompts != prompts && landed:
			// The developer gave the session more to do while its work landed. The job goes on.
			b.log(Event{What: string(Landed), Job: id, From: j.From, Note: v.said, Commit: v.commit})
		case j.Prompts != prompts:
		case v.state == Landed && !landed:
			j.State, j.Note, j.Said, j.Changed = Landed, v.note, v.said, time.Now() // it landed before, and is no news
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

// hold says why the commit head, which passed, waits for the developer, or "". A build may change its own spec, since
// the developer sees that as they try the work.
func (r *Repo) hold(ctx context.Context, j *Job, m Monitor, head string) (string, error) {
	diff := []string{"diff", "--name-only", trunkRef + "..." + head, "--", ".kiln", ".claude"}
	if j.Spec {
		diff = append(diff, ":!"+specs+"/"+j.From+".md")
	}

	rules, err := git(ctx, r.Tree(j.ID), diff...)
	if err != nil {
		return "", err
	}

	if rules != "" {
		files := strings.Split(rules, "\n")
		for i := range files {
			files[i] = span(files[i])
		}

		return "It changes what the developer decides: " + strings.Join(files, ", ") + ".", nil
	}

	if m.Ask {
		return "Work of this monitor lands once the developer accepts it.", nil
	}

	return "", nil
}

// judge takes a job's work as far towards main as it gets. Each step that fails says what the session has to do.
func (r *Repo) judge(ctx context.Context, j *Job, said string, accepted bool) (verdict, error) {
	ahead, v, err := r.committed(ctx, j.ID)
	if err != nil || v.tell != "" {
		return v, err
	}

	if ahead == "" {
		return r.empty(ctx, j, said), nil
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

	for {
		// Main may hold other rules by now, since both the wait for the lock and a gate take their time.
		if c, m, err = r.rules(ctx, j); err != nil {
			return verdict{}, err
		}

		head, v, err := r.pass(ctx, c, j, m)
		if err != nil || v.tell != "" {
			return v, err
		}

		if hold, err := r.hold(ctx, j, m, head); err != nil || hold != "" && !accepted {
			return verdict{state: Ready, note: hold, said: said}, err
		}

		landed, refused, err := r.land(ctx, head)
		if err != nil || refused != "" {
			return verdict{state: Ready, note: refused, said: said}, err
		}

		if landed {
			return verdict{state: Landed, said: said, commit: head}, nil
		}
		// The developer committed to main since the work was rebased, so it has to pass once more.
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

// pass rebases a job's work on main, and runs the gate and the monitor's check on it. head is the commit that passed.
func (r *Repo) pass(ctx context.Context, c Config, j *Job, m Monitor) (head string, v verdict, err error) {
	tree := r.Tree(j.ID)
	var files string
	err = patiently(ctx, func() error {
		_, err := gitNow(ctx, tree, "rebase", "--quiet", "--no-autostash", trunkRef)
		if err == nil {
			return nil
		}

		// A lock may stop a rebase halfway too, and the next try has to find the worktree as this one did.
		files, _ = git(ctx, tree, "diff", "--name-only", "--diff-filter=U")
		_, back := git(ctx, tree, "rebase", "--abort")
		if back == nil {
			// Where the branch is locked, the abort does well and leaves the worktree off it. A rebase starts only
			// without changes, so this overwrites none.
			_, back = git(ctx, tree, "checkout", "--quiet", "--force", "kiln/"+j.ID, "--")
		}

		if back != nil {
			files = "" // the session cannot start a rebase of its own
		}

		return errors.Join(err, back)
	})
	if err != nil {
		if files == "" {
			return "", v, err // such as a commit that could not be signed
		}

		return "", verdict{state: Stuck, note: "its work conflicts with main", tell: "Main moved, and your work " +
			"conflicts with it. Run `git rebase main`, and resolve the conflicts so that both changes keep their " +
			"purpose. The files: " + strings.ReplaceAll(files, "\n", ", ")}, nil
	}

	if err := r.strike(ctx, tree); err != nil {
		return "", v, err
	}

	head, err = git(ctx, tree, "rev-parse", "HEAD")
	if err != nil || head == j.Passed {
		return head, v, err
	}

	failure, err := r.gate(ctx, c, j)
	if err != nil {
		return "", v, err
	}

	if left, err := r.left(ctx, j.ID); err != nil {
		return "", v, err
	} else if failure == "" && left != "" {
		failure = "The gate passed, and left changes that are not committed. Main would lack them. Commit those that " +
			"belong to your work, and have git ignore the rest.\n\n" + left
	}

	if failure == "" && m.Check != "" && m.Recheck {
		failure = r.recheck(ctx, j, m)
	}

	if failure != "" {
		note, _, _ := strings.Cut(failure, "\n")
		return "", verdict{state: Stuck, note: note, tell: failure + "\n\nSee to that, commit, and finish again."}, nil
	}

	j.Passed = head
	return head, v, r.update(ctx, func(b *book) error {
		kept, err := b.job(j.ID)
		if err == nil {
			kept.Passed = head
		}

		return err
	})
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

// strike deletes each report that the commits in a worktree name as fixed. So main never holds a report beside its fix.
func (r *Repo) strike(ctx context.Context, tree string) error {
	said, err := git(ctx, tree, "log", "--format=%B", trunkRef+"..HEAD")
	if err != nil {
		return err
	}

	named := report.FindAllString(strings.Join(fixes.FindAllString(said, -1), "\n"), -1)
	if len(named) == 0 {
		return nil
	}

	there, err := git(ctx, tree, append([]string{"--literal-pathspecs", "ls-files", "--"}, named...)...)
	if err != nil || there == "" {
		return err
	}

	return r.without(ctx, tree, strings.Split(there, "\n"), "docs(bugs): delete what is fixed")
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
	_, err = git(ctx, tree, "commit", "--quiet", "--no-verify", "-m", why)
	return err
}
