package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

const (
	specs = ".kiln/specs"
	// work holds each job's worktree. It lies in the repository, since Claude Code trusts what the developer trusted.
	work = ".kiln/work"
	// reports holds a file for each bug that somebody filed.
	reports = "bugs"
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

// errToLand is why a session cannot end its job as done.
var errToLand = errors.New("this worktree holds work to land. Commit it, and end your turn")

// errDropped is why nothing comes of what is asked of a job, or by its session, until kiln has taken it away.
var errDropped = errors.New("the job was dropped, and kiln is taking it away")

// errUnread is why kiln does not delete a file that main holds in another version than the session read.
var errUnread = errors.New("its session has not read what main holds")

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

			if err := r.resume(ctx, b); err != nil {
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
func (r *Repo) Build(ctx context.Context, spec string) (*job.Facts, error) {
	file := path.Join(specs, spec+".md")
	if err := git.ValidateName(spec); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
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

	b, err := r.book.Read()
	if err != nil {
		return nil, err
	}

	if j, _ := b.Facts(spec); j != nil && j.Spec && j.Read[file] != now {
		if err := r.Say(ctx, spec, reread(r.rebase(ctx, j, ref(spec)), file)); err != nil {
			return j, fmt.Errorf("main holds the changed spec, and its session has not heard of it: %w", err)
		}

		return j, r.book.Update(ctx, func(b *book.Book) error {
			j, err := b.Job(spec)
			if err == nil {
				j.HasRead(file, now)
			}

			return err
		})
	}

	return r.start(ctx, job.Task{ID: spec, From: spec, Spec: true, Source: file, Agent: "kiln:builder",
		Prompt: "Build the spec " + file + "."}, true)
}

// Done records that the job's session found nothing to land, and why.
//
// It refuses while the worktree holds work, which would be lost. A report that needs no fix goes from main, and Done
// refuses once where the session has not read what main holds of it. The monitor leaves all else that its check found
// alone, as after [Repo.Drop], or it would start a session on it at each look.
func (r *Repo) Done(ctx context.Context, id, why string) error {
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	j, err := b.Facts(id)
	if err != nil {
		return err
	}

	if j.State == job.Dropped {
		return errDropped
	}

	left, ahead, err := r.unlanded(ctx, j)
	if err != nil {
		return err
	}

	if left+ahead != "" || j.Landing() {
		return errToLand
	}

	if j.Source != "" && !j.Spec {
		unlock, err := r.book.Lock(ctx, book.MovingMain(j.ID))
		if err != nil {
			return err
		}

		why := "docs(bugs): delete a report that needs no fix\n\n" + why
		read, err := r.discard(ctx, j, j.Read[j.Source], why)

		unlock()

		if errors.Is(err, errUnread) {
			head, err := r.worktree(id).Head(ctx)
			if err != nil {
				return err
			}

			err = r.book.Update(ctx, func(b *book.Book) error {
				kept, err := b.Job(id)
				if err == nil {
					kept.MustRead(map[string]string{j.Source: read}, head)
				}

				return err
			})

			return errors.Join(errors.New(reread("git rebase main", j.Source)), err)
		}

		if err != nil {
			return err
		}
	}

	return r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err != nil {
			return err
		}

		if !j.NothingToLand(why) {
			return errToLand
		}

		is := j.Facts()
		leave(b, &is)

		return nil
	})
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
			leave(b, &was)
		}

		return nil
	})
	if err != nil {
		return err
	}

	if inOwnTab(&was) {
		return r.detach("drop", was.ID) // this process ends with that tab, and so before the work is gone
	}

	// Another kiln may have finished this meanwhile, and a later job may have the ID by now. Settle looks at both.
	return git.Patiently(ctx, func() error { return r.settle(ctx, was.ID) })
}

// Focus shows the tab of a job, and opens it again if it was closed. id may be a session's tab too.
func (r *Repo) Focus(ctx context.Context, id string) error {
	if rex.IsBlock(id) {
		return rex.Focus(ctx, id)
	}

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	j, err := b.Facts(id)
	if err != nil {
		return err
	}

	here, err := rex.Here(ctx, j.Block)
	if err != nil {
		return err
	}

	if !here {
		prompt := ""
		if j.NeedsSession() {
			prompt = cutOff
		}

		if err := r.open(ctx, j, prompt); err != nil {
			return err
		}
	}

	return rex.Focus(ctx, j.Block)
}

// Job returns a job as it is now.
func (r *Repo) Job(id string) (job.Facts, error) {
	b, err := r.book.Read()
	if err != nil {
		return job.Facts{}, err
	}

	j, err := b.Facts(id)
	if err != nil {
		return job.Facts{}, err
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
// worktree holds work after all waits for the developer, unless they dropped it. A landing that was cut off goes on.
// Once the last tab is closed, by whomever, the Rex session that kiln made for them goes too.
func (r *Repo) Settle(ctx context.Context) error {
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	var failed []error

	for _, j := range b.Jobs() {
		if j.Over() && time.Since(j.Changed) > settles {
			failed = append(failed, r.settle(ctx, j.ID))
		}
	}

	failed = append(failed, r.resume(ctx, b))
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

// Tree is the job's worktree.
func (r *Repo) Tree(id string) string { return filepath.Join(r.Top, work, id) }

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

// demand is [Repo.Say] for the job's Unsaid, of which tell is what to do. Where the session cannot be told, the board
// says so, and kiln has to say it anew.
func (r *Repo) demand(ctx context.Context, id, tell string) error {
	failed := r.Say(ctx, id, voice+tell)
	if failed == nil {
		return r.noteHeard(ctx, id, tell)
	}

	return errors.Join(failed, r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			j.NotTold(tell, plain.Quoted("its session has to see to its work, and could not be told", failed)+
				"\n\nWhat it has to do:\n\n"+tell)
		}

		return err
	}))
}

// discard deletes a job's Source from main, in a commit of its own that says why. Where main holds another
// version than read, it fails with errUnread, and returns that one. The caller holds the lock for [book.MovingMain].
func (r *Repo) discard(ctx context.Context, j *job.Facts, read, why string) (now string, err error) {
	for {
		tree, err := r.clean(ctx, gateID, git.Main)
		if err != nil {
			return "", err
		}

		// The commit below stands on this one, so main cannot get another version meanwhile.
		tip, err := tree.Head(ctx)
		if err != nil {
			return "", err
		}

		now, err := r.git.Version(ctx, tip, j.Source)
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

		by, err := r.git.Removal(ctx, head, j.Source)
		if err != nil {
			return "", err
		}

		// This comes before main moves, since kiln may be cut off right after that. Until main holds the commit, the
		// mark stands for nothing.
		err = r.book.Update(ctx, func(b *book.Book) error {
			kept, err := b.Job(j.ID)
			if err == nil {
				kept.Settled(by)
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
	own := inOwnTab(j)
	if j.Block != "" && !own {
		if err := rex.Close(ctx, j.Block); err != nil {
			return err
		}
	}

	if err := r.worktree(id).Remove(ctx); err != nil {
		return err
	}

	if err := r.git.Forget(ctx, ref(id), kept(id)); err != nil {
		return err
	}

	if err := r.book.RemoveLock(id); err != nil {
		return err
	}

	if err := r.book.Update(ctx, func(b *book.Book) error { b.Remove(id); return nil }); err != nil {
		return err
	}

	if !own {
		return r.vacate(ctx)
	}

	// What is left to do once this tab is closed takes a process that outlives it.
	return errors.Join(r.soon(j), rex.Close(ctx, j.Block))
}

// noteHeard notes that the session of a job was told what to do. A kiln that is killed before this has the next one say
// it again.
func (r *Repo) noteHeard(ctx context.Context, id, tell string) error {
	return r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		if j, _ := b.Job(id); j != nil {
			j.Heard(tell)
		}

		return nil
	})
}

// open opens a tab for a job, and starts its session there or goes on with it. Another kiln may have opened it since
// the caller looked. Then the session there gets the words.
func (r *Repo) open(ctx context.Context, j *job.Facts, words string) error {
	c, err := r.Config(ctx)
	if err != nil {
		return err
	}

	unlock, err := r.book.Lock(ctx, book.MovingTabs())
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	kept, err := b.Facts(j.ID)
	if err != nil {
		return err
	}

	if kept.State == job.Dropped {
		return errDropped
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

	if err := r.worktree(j.ID).CheckOut(ctx, ref(j.ID)); err != nil {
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
	err = r.book.Update(ctx, func(b *book.Book) error {
		kept, err := b.Job(j.ID)
		if err == nil {
			kept.Opens()
		}

		return err
	})
	if err != nil {
		return err
	}

	tab := rex.Tab{Place: place, Label: j.ID, Dir: r.Tree(j.ID),
		Command: claude.InTab(c.Session),
		Env: map[string]string{"KILN": self, "KILN_REPO": r.Top, "KILN_JOB": j.ID, "KILN_TITLE": j.ID,
			"KILN_AGENT": j.Agent, "KILN_EFFORT": r.effort(ctx, j.Agent), "KILN_SESSION": j.Session, "KILN_PROMPT": first(j, words)}}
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

	return r.book.Update(ctx, func(b *book.Book) error {
		b.Place = made

		kept, err := b.Job(j.ID)
		if err == nil {
			kept.Opened(j.Block)
		}

		return err
	})
}

// place is the ID of the Rex session where a job's tab opens, or "" where kiln has to make one. The board comes first,
// then the developer's other work on this repository, then its other jobs, then the session that kiln made.
func (r *Repo) place(ctx context.Context, b *book.Book) (string, error) {
	programs, err := r.rex.All(ctx)
	if err != nil {
		return "", err
	}

	ours := map[string]bool{}
	for _, j := range b.Jobs() {
		ours[j.Block] = true
	}

	const jobs, theirs, board = 1, 2, 4

	holds := map[string]int{}

	for _, p := range programs {
		switch {
		case ours[p.Block] || strings.HasPrefix(p.Dir, r.Tree("")+"/"): // a job may open more tabs in its worktree
			holds[p.Place] |= jobs
		case !r.git.HasFolder(ctx, p.Dir):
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
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	var failed []error

	for _, j := range b.Jobs() {
		if !j.NeedsSession() || time.Since(j.Changed) < settles {
			continue
		}

		// A rex that fails says nothing of the tab. A second session in the same worktree would do harm.
		if here, err := rex.Here(ctx, j.Block); err != nil || here {
			failed = append(failed, err)
			continue
		}

		if j.MayReopen() {
			if err := r.open(ctx, &j, cutOff); err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", j.ID, err))
				continue
			}
		}

		failed = append(failed, r.book.Update(ctx, func(b *book.Book) error {
			kept, err := b.Job(j.ID)
			if err == nil {
				kept.Reopened()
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

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	j, err := b.Facts(id)
	if err != nil {
		return err
	}

	if j.State == job.Dropped {
		return errDropped
	}

	limit := goesOn
	err = say(ctx, r.rex, j.Block, words)
	if errors.Is(err, rex.ErrGone) {
		limit = starts
		err = r.open(ctx, j, words)
	}

	if err == nil {
		_ = r.book.Update(ctx, func(b *book.Book) error {
			if j, _ := b.Job(id); j != nil {
				j.WordsArrived()
			}

			return nil
		})
	}

	// The session's hook puts the job back to work. Until then, whoever looks would find that it still waits. No error
	// comes of that, since the words have arrived.
	for start := time.Now(); err == nil && j.State != job.Working && time.Since(start) < limit; {
		time.Sleep(50 * time.Millisecond)

		if now, err := r.Job(id); err != nil || now.Prompts != j.Prompts {
			break
		}
	}

	return err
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
		left, ahead, err := r.unlanded(ctx, j)
		if err != nil {
			return err
		}

		if left+ahead != "" {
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
	c, err := r.Config(ctx)
	if err != nil {
		return nil, err
	}

	tip, err := r.git.MainTip(ctx)
	if err != nil {
		return nil, err
	}

	read, err := r.git.Versions(ctx, tip, specs, reports)
	if err != nil {
		return nil, err
	}

	task.Prompt += "\n\n" + howItLands(task)
	if review && c.Review != "" {
		task.Prompt += "\n\n" + askReview(c, tip, task)
	}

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

	if err := r.open(ctx, j, ""); err != nil {
		return nil, errors.Join(err, r.end(context.WithoutCancel(ctx), task.ID))
	}

	return j, nil
}

// vacate ends the Rex session that kiln made, once no tab is left in it. The caller holds the lock for
// [book.MovingTabs], so that no tab is about to open there.
func (r *Repo) vacate(ctx context.Context) error {
	b, err := r.book.Read()
	if err != nil || b.Place == "" {
		return err
	}

	if gone, err := r.rex.Clear(ctx, b.Place); err != nil || !gone {
		return err
	}

	return r.book.Update(ctx, func(b *book.Book) error { b.Place = ""; return nil })
}

// worktree is what git does in a job's worktree, or in a checkout of kiln's own that has an ID like one.
func (r *Repo) worktree(id string) git.Worktree { return r.git.Worktree(r.Tree(id)) }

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

// askReview is the part of a session's first message that asks for the review. A session may decline a review that only
// a hook asks for. So this names the developer's setting where the session takes its task from.
func askReview(c settings.Config, base string, j job.Task) string {
	skill, args := c.Reviewer()
	args = strings.TrimSpace(args + " " + base + "...HEAD")
	if j.Spec {
		args += ", which builds the spec " + j.Source +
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

// first is what a job's session is told as its tab opens: the job, where the session never started, and otherwise
// words.
func first(j *job.Facts, words string) string {
	switch {
	case j.Session != "":
		return words
	case words == "" || words == cutOff:
		return j.Prompt
	}

	return j.Prompt + "\n\n" + words
}

// howItLands is the part of a session's first message that tells what kiln does with its work, whatever agent it runs.
// Only a session that works on a report hears how to settle one. A build always has something to land, so only a
// monitor's session hears of kiln done. One that is stuck must not run it, since its monitor would then leave the
// problem alone.
func howItLands(j job.Task) string {
	text := "When you end your turn, kiln takes over: in a checkout of its own, it puts your commits on main, runs " +
		"the project's gate, and lands them. What fails comes back to you as your next message. So commit your work, " +
		"and never push or merge it yourself. End with a report for the developer, who did not watch you work. Its " +
		"first sentence stands alone on their board."
	if name := j.Source; name != "" && !j.Spec {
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

// inOwnTab is whether this process runs in the tab of a job, and ends as that closes.
func inOwnTab(j *job.Facts) bool { return j.Block != "" && j.Block == os.Getenv("KILN_BLOCK") }

// leave has a job's monitor leave alone what its check found, for as long as the check finds it. Where no check found
// the job, there is nothing to leave alone, and the monitor looks again when it is due.
func leave(b *book.Book, j *job.Facts) {
	if j.Item != "" {
		w := b.Watch(j.From)
		w.Dropped = append(w.Dropped, j.Item)
		w.Told = slices.DeleteFunc(w.Told, func(item string) bool { return item == j.Item })
	}
}

// ref is the full name of a job's branch, which no tag can stand in for.
func ref(id string) string { return "refs/heads/kiln/" + id }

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
