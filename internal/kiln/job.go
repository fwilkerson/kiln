package kiln

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	specs = ".kiln/specs"
	// work holds each job's worktree. It lies in the repository, since Claude Code trusts what the developer trusted.
	work = ".kiln/work"
	// reports holds a file for each bug that somebody filed.
	reports = "bugs"
	// reopens is how often kiln goes on with a session whose tab closed before it waits for the developer.
	reopens = 3
	// settles is how long a landed job's tab stays open, for whoever is reading it. A job that is just starting has no
	// tab for a moment either.
	settles = time.Minute
	// goesOn is how long a session may take to tell kiln of words that it got.
	goesOn = 5 * time.Second
	// starts is goesOn for a session that has to start first.
	starts = 20 * time.Second
	// voice starts each message that kiln itself writes to a session. All others are a person's words, so it is nothing
	// that a person would type, as they may "kiln: do not land this".
	voice  = "This is kiln, and not the developer: "
	cutOff = voice + "You were cut off. Go on from where you stopped."
)

// report matches the path of a report.
var report = regexp.MustCompile(`^` + reports + `/[^/\n]+\.md$`)

var unsafe = regexp.MustCompile(`[^a-z0-9]+`)

// nameable matches the name of a monitor or a spec that git takes for a branch, since a job may have it for its ID.
var nameable = regexp.MustCompile(`^[\pL\pM\pN_-]+(\.[\pL\pM\pN_-]+)*$`)

// errToLand is why a session cannot end its job as done.
var errToLand = errors.New("this worktree holds work to land. Commit it, and end your turn")

// errUnread is why kiln does not delete a file that main holds in another version than the session read.
var errUnread = errors.New("its session has not read what main holds")

// first is what a session is told as its tab opens: the job, where the session never started, and otherwise words.
func (j *Job) first(words string) string {
	switch {
	case j.Session != "":
		return words
	case words == "" || words == cutOff:
		return j.Prompt
	}

	return j.Prompt + "\n\n" + words
}

// Accept lands the work of a job that is [Ready], and ends the job. The accept is for the change as it was when the job
// began to wait, also where the session first has to repair the work. It ends once the job comes to another state, or a
// person says more to the session. seen is the job as the developer saw it.
//
// A process of its own lands the work, so it lands also where Accept is cut off. Accept only waits for it, and says why
// the work did not land.
func (r *Repo) Accept(ctx context.Context, seen Job) error {
	// A second accept of the same job waits here until the first has ended the job.
	unlock, err := r.claim(ctx, accepting(seen.ID), "the accept of "+seen.ID)
	if err != nil {
		return err
	}

	defer unlock()

	var was Job

	err = r.update(ctx, func(b *book) error {
		if b.Jobs[seen.ID] == nil {
			return fmt.Errorf("%s is over, so there is nothing to accept", seen.ID)
		}

		kept, err := b.unchanged(seen)
		if err != nil {
			return err
		}

		err = b.accept(kept)
		was = *kept

		return err
	})
	if err != nil {
		return err
	}

	var tried time.Time

	for ; ; time.Sleep(50 * time.Millisecond) {
		b, err := r.read()
		if err != nil {
			return err
		}

		// Until the kiln at it lets go, the session may still have to hear of it.
		if over, err := r.arrived(b.Jobs[was.ID], &was); over || err != nil {
			if err == nil && b.Jobs[was.ID] != nil {
				err = r.settle(ctx, was.ID)
			}

			return err
		}

		if time.Since(tried) > time.Second {
			tried = time.Now()

			if err := r.resume(b); err != nil {
				return err
			}
		}

		if ctx.Err() != nil {
			return fmt.Errorf("%s goes on landing without this: %w", was.ID, ctx.Err())
		}
	}
}

// Build starts a session on a spec. To build a spec is to approve it, so Build first commits what the main checkout
// holds of it. Where the spec has a job already, the session of that one hears that the spec changed.
func (r *Repo) Build(ctx context.Context, spec string) (*Job, error) {
	file := path.Join(specs, spec+".md")
	if err := validateName(spec); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	if err := r.approve(ctx, spec, file); err != nil {
		return nil, err
	}

	now, err := r.version(ctx, trunkRef, file)
	if err != nil {
		return nil, err
	}

	if now == "" {
		return nil, fmt.Errorf("neither main nor its checkout holds %s", file)
	}

	b, err := r.read()
	if err != nil {
		return nil, err
	}

	if j := b.Jobs[spec]; j != nil && j.Spec && j.Read[file] != now {
		if err := r.Say(ctx, spec, reread(r.rebase(ctx, j, ref(spec)), file)); err != nil {
			return j, fmt.Errorf("main holds the changed spec, and its session has not heard of it: %w", err)
		}

		return j, r.update(ctx, func(b *book) error {
			j, err := b.job(spec)
			if err == nil {
				j.Read[file] = now
			}

			return err
		})
	}

	return r.start(ctx, Job{ID: spec, From: spec, Spec: true, Agent: "kiln:builder",
		Prompt: "Build the spec " + file + "."}, true)
}

// Done records that the job's session found nothing to land, and why.
//
// It refuses while the worktree holds work, which would be lost. A report that needs no fix goes from main, and Done
// refuses once where the session has not read what main holds of it. The monitor leaves all else that its check found
// alone, as after [Repo.Drop], or it would start a session on it at each look.
func (r *Repo) Done(ctx context.Context, id, why string) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	left, ahead, err := r.unlanded(ctx, j)
	if err != nil {
		return err
	}

	if left+ahead != "" || j.landing() {
		return errToLand
	}

	if j.Source() != "" && !j.Spec {
		unlock, err := r.claim(ctx, "land.lock", "the landing of "+j.ID)
		if err != nil {
			return err
		}

		why := "docs(bugs): delete a report that needs no fix\n\n" + why
		read, err := r.discard(ctx, j, j.Read[j.Source()], why)

		unlock()

		if errors.Is(err, errUnread) {
			head, err := r.head(ctx, id)
			if err != nil {
				return err
			}

			return errors.Join(errors.New(reread("git rebase main", j.Source())), r.update(ctx, func(b *book) error {
				j, err := b.job(id)
				if err == nil {
					j.hasToRead(map[string]string{j.Source(): read}, head)
				}

				return err
			}))
		}

		if err != nil {
			return err
		}
	}

	return r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err != nil {
			return err
		}

		return b.done(j, why)
	})
}

// Drop closes a job's tab, and deletes its work. seen is the job as the developer saw it. A monitor then leaves what
// its check found alone, for as long as the check goes on finding it.
func (r *Repo) Drop(ctx context.Context, seen Job) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	if _, err := b.unchanged(seen); err != nil {
		return err
	}

	return r.end(ctx, seen.ID, Dropped)
}

// Focus shows the tab of a job, and opens it again if it was closed. id may be a session's tab too.
func (r *Repo) Focus(ctx context.Context, id string) error {
	if rex.IsBlock(id) {
		return rex.Focus(ctx, id)
	}

	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	here, err := rex.Here(ctx, j.Block)
	if err != nil {
		return err
	}

	if !here {
		prompt := ""
		if j.needsSession() {
			prompt = cutOff
		}

		if err := r.open(ctx, j, prompt); err != nil {
			return err
		}
	}

	return rex.Focus(ctx, j.Block)
}

// Job returns a job as it is now.
func (r *Repo) Job(id string) (Job, error) {
	b, err := r.read()
	if err != nil {
		return Job{}, err
	}

	j, err := b.job(id)
	if err != nil {
		return Job{}, err
	}

	return *j, nil
}

// Press presses a key in a session's tab, as [claude.Press] does. saw is what [Repo.Screen] returned as the developer
// chose the key.
func (r *Repo) Press(ctx context.Context, block, key string, asked rex.Status, saw string) error {
	return claude.Press(ctx, r.rex, block, key, asked, saw)
}

// Reply is [Repo.Say] for words that the developer wrote on the board, as [claude.Reply] has it. saw is what
// [Repo.Screen] returned.
func (r *Repo) Reply(ctx context.Context, id, words string, asked rex.Status, saw string) error {
	return r.say(ctx, id, words, func(ctx context.Context, server *rex.Server, block, words string) error {
		return claude.Reply(ctx, server, block, words, asked, saw)
	})
}

// Say sends the developer's words to the session of a job, and opens its tab again if it was closed. id may be a
// session's tab too. A session that asks a question takes the words for the answer. Say fails where the session shows
// something that takes no words, such as a permission to give.
func (r *Repo) Say(ctx context.Context, id, words string) error {
	return r.say(ctx, id, words, claude.Say)
}

// Settle ends each job that has been over for a minute: it closes the tab and deletes the worktree. A job whose
// worktree holds work after all waits for the developer. A landing that was cut off goes on. Once the last tab is
// closed, by whomever, the Rex session that kiln made for them goes too.
func (r *Repo) Settle(ctx context.Context) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	var failed []error

	for id, j := range b.Jobs {
		if j.Over() && time.Since(j.Changed) > settles {
			failed = append(failed, r.settle(ctx, id))
		}
	}

	failed = append(failed, r.resume(b))
	if b.Place != "" {
		// The board settles before each look, and must not wait here while a job opens.
		unlock, err := tryLock(ctx, r.path("tabs.lock"))
		if err == nil && unlock != nil {
			err = r.vacate(ctx)

			unlock()
		}

		failed = append(failed, err)
	}

	return errors.Join(failed...)
}

// Tree is the job's worktree.
func (r *Repo) Tree(id string) string { return filepath.Join(r.Top, work, id) }

// approve commits a spec as the main checkout holds it, unless main holds that. A commit hook may fix the spec, and
// refuse the commit for that alone. What it fixed is then committed, in one more try: a hook could go on for ever.
func (r *Repo) approve(ctx context.Context, spec, file string) error {
	full := filepath.Join(r.Top, file)
	if _, err := os.Stat(full); err != nil {
		return nil // main may hold it, while another branch is checked out
	}

	left := func() (string, error) {
		return gitNow(ctx, r.Top, "status", "--porcelain", "--untracked-files=all", "--", file)
	}

	// commit is whether the file changed while the hook refused it.
	commit := func() (fixed bool, err error) {
		was, err := os.ReadFile(full)
		if err != nil {
			return false, err
		}

		if _, err := gitNow(ctx, r.Top, "add", "--", file); err != nil {
			return false, err
		}

		// The status also told of a file whose staged version alone differed, and a hook may undo the change.
		if left, err := left(); err != nil || left == "" {
			return false, err
		}

		// The path leaves out what else the developer has staged.
		_, err = gitNow(ctx, r.Top, "commit", "--quiet", "-m", "docs("+spec+"): approve the spec", "--", file)
		if err != nil {
			is, gone := os.ReadFile(full)
			return gone == nil && !bytes.Equal(is, was), err
		}

		// A fix that the hook staged is in the commit, and not in the index that git goes back to.
		_, err = gitNow(ctx, r.Top, "reset", "--quiet", "--", file)

		return false, err
	}

	return patiently(ctx, func() error {
		if left, err := left(); err != nil || left == "" {
			return err
		}

		if on, err := gitNow(ctx, r.Top, "symbolic-ref", "--quiet", "HEAD"); err != nil || on != trunkRef {
			return fmt.Errorf("%s is not committed, and %s is not on main: commit the spec on main first", file, r.Top)
		}

		fixed, err := commit()
		if fixed {
			_, err = commit()
		}

		return err
	})
}

// arrived is whether a job that the developer accepted has landed. now is the job at the moment, or nil. The error says
// why its work did not land.
func (r *Repo) arrived(now, was *Job) (bool, error) {
	switch {
	case now == nil || !now.Started.Equal(was.Started) || now.State == Landed || now.Landed != was.Landed:
		return true, nil
	case now.lands(was.Lands):
		return false, nil
	case now.State != Working:
		return false, errors.New(cmp.Or(now.Note, fmt.Sprintf("%s did not land, and is %s now", now.ID, now.State)))
	case !now.accepted():
		return false, errors.New(saidMore)
	}

	if busy, err := r.busy(now.ID); err != nil || busy {
		return false, err // its session is yet to hear what is missing
	}

	return false, fmt.Errorf("the work no longer passes, so its session was told to see to it: %s", now.Note)
}

// checkout makes the worktree of a job on its branch, from main's tip, unless it is there.
func (r *Repo) checkout(ctx context.Context, id string) error {
	if r.has(id) {
		return nil
	}

	if err := r.clear(ctx, id); err != nil {
		return err
	}

	if err := r.hideWork(); err != nil {
		return err
	}

	at := trunkRef
	if _, err := git(ctx, r.Top, "rev-parse", "--verify", "--quiet", ref(id)); err == nil {
		at = ref(id) // the worktree was deleted, and its branch was not
	}

	_, err := git(ctx, r.Top, "worktree", "add", "--force", "-B", "kiln/"+id, r.Tree(id), at)

	return err
}

// clear deletes the worktree of a job, or what is left of it, and has git forget it.
func (r *Repo) clear(ctx context.Context, id string) error {
	if err := remove(r.Tree(id)); err != nil {
		return err
	}

	list, err := git(ctx, r.Top, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}

	// git worktree prune would forget the developer's own worktrees too, where one is on a disk that is not there now.
	if slices.Contains(strings.Split(list, "\n"), "worktree "+r.Tree(id)) {
		_, err = git(ctx, r.Top, "worktree", "remove", "--force", "--force", r.Tree(id))
	}

	return err
}

// demand is [Repo.Say] for what a job has to do before its work can land. was is the job before kiln noted that. Where
// the session does not hear it, the board says so, and kiln has to say it anew.
func (r *Repo) demand(ctx context.Context, was *Job, words string) error {
	failed := r.Say(ctx, was.ID, voice+words)
	if failed == nil {
		return nil
	}

	return errors.Join(failed, r.update(context.WithoutCancel(ctx), func(b *book) error {
		j, err := b.job(was.ID)
		if err != nil {
			return err
		}

		b.noteSessionNotTold(j, was.Read,
			quoted("its session has to see to its work, and could not be told", failed)+
				"\n\nWhat it has to do:\n\n"+strings.TrimPrefix(words, voice))

		return nil
	}))
}

// discard deletes a job's [Job.Source] from main, in a commit of its own that says why. Where main holds another
// version than read, it fails with errUnread, and returns that one. The caller holds land.lock.
func (r *Repo) discard(ctx context.Context, j *Job, read, why string) (now string, err error) {
	for {
		tree, err := r.clean(ctx, gateID, trunkRef)
		if err != nil {
			return "", err
		}

		// The commit below stands on this one, so main cannot get another version meanwhile.
		tip, err := git(ctx, tree, "rev-parse", "HEAD")
		if err != nil {
			return "", err
		}

		now, err := r.version(ctx, tip, j.Source())
		if err != nil || now == "" {
			return "", err // it is gone already, as where kiln was cut off here
		}

		if now != read {
			return now, errUnread
		}

		if err := r.deleteFileAndCommit(ctx, tree, j.Source(), why); err != nil {
			return "", err
		}

		head, err := git(ctx, tree, "rev-parse", "HEAD")
		if err != nil {
			return "", err
		}

		by, err := r.removal(ctx, head, j.Source())
		if err != nil {
			return "", err
		}

		// This comes before main moves, since kiln may be cut off right after that. Until main holds the commit, the
		// mark stands for nothing.
		err = r.update(ctx, func(b *book) error {
			kept, err := b.job(j.ID)
			if err == nil {
				kept.Settled = by
			}

			return err
		})
		if err != nil {
			return "", err
		}

		moved, refused, err := r.move(ctx, head)
		if refused != "" {
			return "", errors.New(refused)
		}

		if err != nil || moved {
			return "", err
		}
	}
}

// end closes a job's tab, deletes its worktree and its branch, and forgets the job.
func (r *Repo) end(ctx context.Context, id, what string) error {
	return patiently(ctx, func() error {
		unlock, err := lock(ctx, r.path("tabs.lock"))
		if err != nil {
			return err
		}

		defer unlock()

		return r.endLocked(ctx, id, what)
	})
}

// endLocked is end for a caller that holds tabs.lock. It does not wait for another git, since the board settles before
// each look. A later try goes on from where this one stopped.
func (r *Repo) endLocked(ctx context.Context, id, what string) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	// The developer may accept a job in its own tab. This process ends with that tab, so it closes last.
	own := j.Block != "" && j.Block == os.Getenv("KILN_BLOCK")
	if j.Block != "" && !own {
		if err := rex.Close(ctx, j.Block); err != nil {
			return err
		}
	}

	if err := r.clear(ctx, id); err != nil {
		return err
	}

	for _, name := range []string{ref(id), kept(id)} {
		// update-ref takes a branch that is gone already for deleted.
		if _, err := gitNow(ctx, r.Top, "update-ref", "-d", name); err != nil {
			return err
		}
	}

	for _, name := range []string{landing(id), accepting(id)} {
		if err := os.Remove(r.path(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	err = r.update(ctx, func(b *book) error {
		delete(b.Jobs, id)

		if what != "" {
			b.log(j.event(what, j.Report()))
		}

		if what == Dropped {
			b.leave(j)
		}

		return nil
	})
	if err != nil {
		return err
	}

	if !own {
		return r.vacate(ctx)
	}

	// What is left to do once this tab is closed takes a process that outlives it.
	return errors.Join(r.soon(j), rex.Close(ctx, j.Block))
}

// has is whether the worktree of a job is there. A directory without .git is no worktree: git would take the checkout
// around it for one, which is the developer's.
func (r *Repo) has(id string) bool {
	_, err := os.Stat(filepath.Join(r.Tree(id), ".git"))
	return err == nil
}

// hideWork has git ignore the worktrees, with no change to the project's own .gitignore.
func (r *Repo) hideWork() error {
	dir := filepath.Join(r.Top, work)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644)
}

// open opens a tab for a job, and starts its session there or goes on with it. Another kiln may have opened it since
// the caller looked. Then the session there gets the words.
func (r *Repo) open(ctx context.Context, j *Job, words string) error {
	c, err := r.Config(ctx)
	if err != nil {
		return err
	}

	unlock, err := lock(ctx, r.path("tabs.lock"))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.read()
	if err != nil {
		return err
	}

	kept, err := b.job(j.ID)
	if err != nil {
		return err
	}

	if here, err := rex.Here(ctx, kept.Block); err != nil {
		return err
	} else if here {
		j.Block = kept.Block

		if words == "" || words == cutOff {
			return nil
		}

		return claude.Say(ctx, r.rex, j.Block, words)
	}

	if err := r.checkout(ctx, j.ID); err != nil {
		return err
	}

	place, err := r.place(ctx, b)
	if err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	// The session may start before Open returns, and its first event names its tab. A kiln that is killed in between
	// leaves the job without a tab for a minute, and not with the old one.
	err = r.update(ctx, func(b *book) error {
		kept, err := b.job(j.ID)
		if err == nil {
			kept.Block, kept.Starts, kept.Changed = "", true, time.Now()
		}

		return err
	})
	if err != nil {
		return err
	}

	tab := rex.Tab{Place: place, Label: j.ID, Dir: r.Tree(j.ID),
		Command: claude.InTab(c.Session),
		Env: map[string]string{"KILN": self, "KILN_REPO": r.Top, "KILN_JOB": j.ID, "KILN_TITLE": j.ID,
			"KILN_AGENT": j.Agent, "KILN_EFFORT": r.effort(ctx, j.Agent), "KILN_SESSION": j.Session, "KILN_PROMPT": j.first(words)}}
	// Once Rex has opened the tab, the book has to say so, even where the developer stops this kiln.
	ctx = context.WithoutCancel(ctx)
	made := b.Place
	if place == "" {
		made, j.Block, err = rex.New(ctx, "kiln-"+r.Name(), tab)
	} else {
		j.Block, err = rex.Open(ctx, tab)
	}

	if err != nil {
		return err
	}

	return r.update(ctx, func(b *book) error {
		b.Place = made

		kept, err := b.job(j.ID)
		if err == nil {
			kept.Block, kept.Changed = j.Block, time.Now()
		}

		return err
	})
}

// place is the ID of the Rex session where a job's tab opens, or "" where kiln has to make one. The board comes first,
// then the developer's other work on this repository, then its other jobs, then the session that kiln made.
func (r *Repo) place(ctx context.Context, b *book) (string, error) {
	programs, err := r.rex.All(ctx)
	if err != nil {
		return "", err
	}

	ours := map[string]bool{}
	for _, j := range b.Jobs {
		ours[j.Block] = true
	}

	const jobs, theirs, board = 1, 2, 4

	holds := map[string]int{}

	for _, p := range programs {
		switch {
		case ours[p.Block] || strings.HasPrefix(p.Dir, r.Tree("")+"/"): // a job may open more tabs in its worktree
			holds[p.Place] |= jobs
		case !r.holds(ctx, p.Dir):
		case p.App == App:
			holds[p.Place] |= board
		default:
			holds[p.Place] |= theirs
		}
	}

	best := ""
	for _, p := range programs { // in Rex's order, of which the first counts
		if holds[p.Place] > holds[best] {
			best = p.Place
		}
	}

	if best != "" {
		return best, nil
	}

	here, err := rex.Here(ctx, b.Place)
	if err != nil || !here {
		return "", err
	}

	return b.Place, nil
}

// revive goes on with each session that was at work when its tab closed, as when the laptop restarts.
func (r *Repo) revive(ctx context.Context) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	var failed []error

	for id, j := range b.Jobs {
		if !j.needsSession() || time.Since(j.Changed) < settles {
			continue
		}

		// A rex that fails says nothing of the tab. A second session in the same worktree would do harm.
		if here, err := rex.Here(ctx, j.Block); err != nil || here {
			failed = append(failed, err)
			continue
		}

		if j.Reopened < reopens {
			if err := r.open(ctx, j, cutOff); err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", id, err))
				continue
			}
		}

		failed = append(failed, r.update(ctx, func(b *book) error {
			kept, err := b.job(id)
			if err == nil {
				b.reopened(kept)
			}

			return err
		}))
	}

	return errors.Join(failed...)
}

func (r *Repo) say(ctx context.Context, id, words string,
	say func(ctx context.Context, server *rex.Server, block, words string) error) error {
	if rex.IsBlock(id) {
		return say(ctx, r.rex, id, words)
	}

	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	limit := goesOn
	err = say(ctx, r.rex, j.Block, words)
	if errors.Is(err, rex.ErrGone) {
		limit = starts
		err = r.open(ctx, j, words)
	}

	if err == nil {
		// One whose session stopped is at work for the book, and starts on the words in a moment.
		_ = r.update(ctx, func(b *book) error {
			if j := b.Jobs[id]; j != nil && j.State == Working {
				j.Changed = time.Now()
			}

			return nil
		})
	}

	// The session's hook puts the job back to work. Until then, whoever looks would find that it still waits. No error
	// comes of that, since the words have arrived.
	for start := time.Now(); err == nil && j.State != Working && time.Since(start) < limit; {
		time.Sleep(50 * time.Millisecond)

		if now, err := r.Job(id); err != nil || now.Prompts != j.Prompts {
			break
		}
	}

	return err
}

// settle ends a job that is over, unless its worktree holds work.
func (r *Repo) settle(ctx context.Context, id string) error {
	unlock, err := lock(ctx, r.path("tabs.lock"))
	if err != nil {
		return err
	}

	defer unlock()

	// Another kiln may have settled the job meanwhile, or the developer gave its session more to do.
	b, err := r.read()
	if err != nil {
		return err
	}

	j := b.Jobs[id]
	if j == nil || !j.Over() {
		return nil
	}

	if r.has(id) {
		left, ahead, err := r.unlanded(ctx, j)
		if err != nil {
			return err
		}

		if left+ahead != "" {
			return r.update(ctx, func(b *book) error {
				if j, err := b.job(id); err == nil && j.Over() {
					b.lose(j, "it is over, and its worktree still holds work that main lacks. Tell its session "+
						"to finish that, or drop the job")
				}

				return nil
			})
		}
	}

	return r.endLocked(ctx, id, "")
}

// start enters a job in the book, and opens its tab. A job that cannot open leaves nothing behind.
func (r *Repo) start(ctx context.Context, j Job, review bool) (*Job, error) {
	c, err := r.Config(ctx)
	if err != nil {
		return nil, err
	}

	tip, err := r.tip(ctx)
	if err != nil {
		return nil, err
	}

	if j.Read, err = r.versions(ctx, tip, specs, reports); err != nil {
		return nil, err
	}

	j.Prompt += "\n\n" + howItLands(j)
	if review && c.Review != "" {
		j.Prompt += "\n\n" + askReview(c, tip, j)
	}

	j.Started, j.Changed = time.Now(), time.Now()

	err = r.update(ctx, func(b *book) error {
		if there := b.Jobs[j.ID]; there != nil {
			return fmt.Errorf("%s has a job already, which is %s: drop it, or tell its session what you want",
				j.ID, there.State)
		}

		b.started(&j)

		return nil
	})
	if err != nil {
		return nil, err
	}

	if err := r.open(ctx, &j, ""); err != nil {
		return nil, errors.Join(err, r.end(context.WithoutCancel(ctx), j.ID, ""))
	}

	return &j, nil
}

// vacate ends the Rex session that kiln made, once no tab is left in it. The caller holds tabs.lock, so that no tab is
// about to open there.
func (r *Repo) vacate(ctx context.Context) error {
	b, err := r.read()
	if err != nil || b.Place == "" {
		return err
	}

	if gone, err := r.rex.Clear(ctx, b.Place); err != nil || !gone {
		return err
	}

	return r.update(ctx, func(b *book) error { b.Place = ""; return nil })
}

// accepting is the lock that a kiln holds while it waits for the accepted work of a job to land.
func accepting(id string) string { return "accept-" + id + ".lock" }

// askReview is the part of a session's first message that asks for the review. A session may decline a review that only
// a hook asks for. So this names the developer's setting where the session takes its task from.
func askReview(c Config, base string, j Job) string {
	skill, args := c.reviewer()
	args = strings.TrimSpace(args + " " + base + "...HEAD")
	if j.Spec {
		args += ", which builds the spec " + j.Source() +
			": report too where it does not do what the spec says"
	}

	return fmt.Sprintf("Once your work is committed, run the skill `%s` on it with the args `%s`. The developer asks "+
		"for this review in .kiln/kiln.json. Fix what it finds, unless you know that a finding is wrong or not "+
		"worth a change, and commit.\n\nThe same holds for what you commit later because the developer asks for more, "+
		"also by an answer, or because the spec or the report changed: once all of that is committed, have what is "+
		"new reviewed, in one review. Fixes of what a review found need no other, and neither do repairs of what kiln "+
		"sends back, "+
		"unless the developer said more before you committed them.",
		skill, args)
}

// howItLands is the part of a session's first message that tells what kiln does with its work, whatever agent it runs.
// Only a session that works on a report hears how to settle one. A build always has something to land, so only a
// monitor's session hears of kiln done. One that is stuck must not run it, since its monitor would then leave the
// problem alone.
func howItLands(j Job) string {
	text := "When you end your turn, kiln takes over: in a checkout of its own, it puts your commits on main, runs " +
		"the project's gate, and lands them. What fails comes back to you as your next message. So commit your work, " +
		"and never push or merge it yourself. End with a report for the developer, who did not watch you work. Its " +
		"first sentence stands alone on their board."
	if name := j.Source(); name != "" && !j.Spec {
		text += " In your commit, delete `" + name + "`, and any other report in `" + reports +
			"/` that your work settles."
	}

	if !j.Spec {
		text += " Where nothing needs doing, run `kiln done \"<why>\"` in the shell before you end, which closes the " +
			"job for good. Where you are stuck, end with a report of what stopped you, and the job waits for the " +
			"developer."
	}

	return text
}

// ref is the full name of a job's branch, which no tag can stand in for.
func ref(id string) string { return "refs/heads/kiln/" + id }

// remove deletes a worktree, also where a program left a directory in it that cannot be written, such as Go's module
// cache.
func remove(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}

		return nil
	})

	return os.RemoveAll(dir)
}

// reread tells a session of specs and reports that main holds in a version it has not read. The session may have
// deleted them in its worktree. rebase is the command by which it puts its work on main.
func reread(rebase string, files ...string) string {
	return "Main holds a version of " + strings.Join(files, ", ") + " that you have not read, and it goes from " +
		"main once you are done. Run `" + rebase + "`, read what `git show 'main:" +
		strings.Join(files, "' 'main:") + "'` prints, and see to what is new."
}

// slug makes a job's ID of a monitor's name and what it found. It keeps all of that, since only the check knows which
// part tells one item from the next. An ID that is longer than [claude.MaxName] loses its middle. taken are the IDs in
// use.
func slug(monitor, item string, taken func(id string) bool) string {
	const half = claude.MaxName / 2

	name := unsafe.ReplaceAllString(strings.ToLower(strings.TrimSuffix(item, ".md")), "-")
	// The monitor bugs finds bugs/a-report.md, and one bugs in the name is enough.
	name = strings.TrimPrefix(strings.Trim(name, "-"), monitor+"-")
	id := strings.Trim(monitor+"-"+name, "-")
	if all := []rune(id); len(all) > 2*half {
		id = strings.Trim(string(all[:half]), "-") + "-" + strings.Trim(string(all[len(all)-half+1:]), "-")
	}

	if !taken(id) {
		return id
	}

	for n := 2; ; n++ {
		if next := fmt.Sprintf("%s-%d", id, n); !taken(next) {
			return next
		}
	}
}

// validateName says what is wrong with the name of a monitor or a spec, or returns nil.
func validateName(name string) error {
	if !nameable.MatchString(name) || strings.HasSuffix(name, ".lock") {
		return errors.New("its name may hold only letters, digits, -, _ and single dots between them, " +
			"and not end in .lock")
	}

	return nil
}
