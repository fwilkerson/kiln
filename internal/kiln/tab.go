package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex"
)

// Focus shows the tab of a job, and opens it again if it was closed or Rex restarted. id may be a session's tab too.
func (r *Repo) Focus(ctx context.Context, id string) error {
	if rex.IsBlock(id) {
		return r.rex.Focus(ctx, id)
	}

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	j, err := b.Facts(id)
	if err != nil {
		return err
	}

	runs, err := r.rex.Runs(ctx, j.Block)
	if err != nil {
		return err
	}

	if !runs {
		prompt := ""
		if j.NeedsSession() {
			prompt = cutOff
		}

		if err := r.open(ctx, j, prompt); err != nil {
			return err
		}
	}

	return r.rex.Focus(ctx, j.Block)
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

// Say sends the developer's words to the session of a job, and opens its tab again as [Repo.Focus] does. id may be a
// session's tab too. A session that asks a question takes the words for the answer, and asks is what it still asks
// then, as [claude.Say] has it. Say fails where the session shows something that takes no words, such as a permission
// to give. The coordinator hears it where another session says them, or they would count as the developer's.
func (r *Repo) Say(ctx context.Context, id, words string) (asks string, err error) {
	if r.env.get(claude.InSession) != "" {
		b, err := r.book.Read()
		if err != nil {
			return "", err
		}

		if id == b.Coordinator.Block() {
			words = voice + "Another session says: " + words
		}
	}

	err = r.say(ctx, id, words, func(ctx context.Context, server *rex.Server, block, words string) (err error) {
		asks, err = claude.Say(ctx, server, block, words)
		return err
	})

	return asks, err
}

// Screen returns what a job's tab shows, with its colors, once the tab has the room that there is to show it in.
func (r *Repo) Screen(ctx context.Context, block string, columns, rows int) (string, error) {
	_ = r.rex.Fit(ctx, block, columns, rows) // without the room, the tab can still be read
	return r.rex.Screen(ctx, block)
}

const (
	// hearTime is how long a session may take to tell kiln of words that it got.
	hearTime = 5 * time.Second
	// startupTime is hearTime for a session that has to start first.
	startupTime = 20 * time.Second
)

// inOwnTab is whether this process runs in the tab of a job, and ends as that closes.
func (r *Repo) inOwnTab(j *job.Facts) bool {
	return j.Block != "" && j.Block == r.env.get("KILN_BLOCK")
}

// open opens a tab for a job, and starts its session there or goes on with it. Another kiln may have opened it since
// the caller looked. Then the session there gets the words.
func (r *Repo) open(ctx context.Context, j *job.Facts, words string) error {
	c, err := r.configToWork(ctx)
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

	switch kept.State {
	case job.Dropped:
		return job.ErrDropped
	case job.Queued:
		return notDue(kept)
	}

	if runs, err := r.rex.Runs(ctx, kept.Block); err != nil {
		return err
	} else if runs {
		j.Block, j.TabEffort = kept.Block, kept.TabEffort

		if words == "" || words == cutOff {
			return nil
		}

		_, err := claude.Say(ctx, r.rex, j.Block, words)

		return err
	}

	if err := r.worktree(j.ID).CheckOut(ctx, job.Branch(j.ID)); err != nil {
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

	// After a restart of Rex, the old tab is still there. Someone may have resumed the session by hand in its shell,
	// and a second one in the same worktree would do harm. So it closes first, unless this kiln runs there.
	if kept.Block != "" && kept.Block != r.env.get(rex.EnvBlock) {
		if err := r.rex.Close(ctx, kept.Block); err != nil {
			return err
		}
	}

	// Someone may have asked for another effort since the caller looked.
	effort := cmp.Or(kept.Effort, r.effort(ctx, j.Agent))

	// The session may start before Open returns, and its first event names its tab. A kiln that is killed in between
	// leaves the job without a tab for a minute, and not with the old one.
	err = r.book.Update(ctx, func(b *book.Book) error {
		kept, err := b.Job(j.ID)
		if err == nil {
			kept.Opens(effort)
		}

		return err
	})
	if err != nil {
		return err
	}

	tab := rex.Tab{Place: place, Label: j.ID, Dir: r.Tree(j.ID),
		Command: claude.InTab(c.Session),
		Env: map[string]string{"KILN": self, "KILN_REPO": r.Top, "KILN_JOB": j.ID, "KILN_TITLE": j.ID,
			"KILN_AGENT": j.Agent, "KILN_EFFORT": effort, "KILN_SESSION": j.Session,
			"KILN_PROMPT": openingPrompt(j, words), "KILN_SETTINGS": r.sessionSettings(r.Tree(j.ID), nil, notPermitted)}}
	// Once Rex has opened the tab, the book has to say so, even where the developer stops this kiln.
	ctx = context.WithoutCancel(ctx)

	made, block, err := r.openTab(ctx, b, tab)
	if err != nil {
		return err
	}

	j.Block, j.TabEffort = block, effort

	return r.book.Update(ctx, func(b *book.Book) error {
		b.Place = made

		kept, err := b.Job(j.ID)
		if err == nil {
			kept.Opened(j.Block)
		}

		return err
	})
}

// openTab opens a tab in the place that [Repo.place] gave. made is the Rex session that kiln made, now or before.
func (r *Repo) openTab(ctx context.Context, b *book.Book, tab rex.Tab) (made, block string, err error) {
	if tab.Place == "" {
		return r.rex.OpenInNewSession(ctx, "kiln-"+r.name(), tab)
	}

	block, err = r.rex.Open(ctx, tab)

	return b.Place, block, err
}

// place is the ID of the Rex session where a tab of kiln's opens, or "" where kiln has to make one. The board comes
// first, then the developer's other work on this repository, then its other jobs, then the session that kiln made.
// Where Rex knows no folder of the tab in which this kiln runs, as while a shell starts, that tab is on the repository.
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
		if p.Dir == "" && p.Block == r.env.get(rex.EnvBlock) {
			p.Dir = r.Top
		}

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

	here, err := r.rex.Exists(ctx, b.Place)
	if err != nil || !here {
		return "", err
	}

	return b.Place, nil
}

// revive goes on with each session that was at work when its tab closed, or when Rex or the laptop restarted.
func (r *Repo) revive(ctx context.Context) error {
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	var failed []error

	for _, j := range b.Jobs() {
		if !j.NeedsSession() || time.Since(j.Changed) < lingerTime {
			continue
		}

		// A rex that fails says nothing of the tab. A second session in the same worktree would do harm.
		if runs, err := r.rex.Runs(ctx, j.Block); err != nil || runs {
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
		return job.ErrDropped
	}

	limit := hearTime

	runs, err := r.rex.Runs(ctx, j.Block)
	if err != nil {
		return err
	}

	err = rex.ErrGone
	if runs {
		err = say(ctx, r.rex, j.Block, words)
	}

	if errors.Is(err, rex.ErrGone) {
		limit = startupTime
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

// vacate ends the Rex session that kiln made, once no tab is left in it. The caller holds the lock for
// [book.MovingTabs], so that no tab is about to open there.
func (r *Repo) vacate(ctx context.Context) error {
	b, err := r.book.Read()
	if err != nil || b.Place == "" {
		return err
	}

	if gone, err := r.rex.EndIfEmpty(ctx, b.Place); err != nil || !gone {
		return err
	}

	return r.book.Update(ctx, func(b *book.Book) error { b.Place = ""; return nil })
}
