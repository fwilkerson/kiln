package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
)

// AwaitDetached returns once each process has ended that r started to outlive this one, such as one that lands work.
// Main may have the work before that, while the process still writes the book and the log. A test has to await them
// before it deletes the repository. What those processes start in turn is theirs.
func (r *Repo) AwaitDetached() { r.detached.Wait() }

// Follow does what is left once a job of a monitor is no longer at work. If the monitor is on, it goes on with what
// its last look could not start. A minute later, the tab of a job that is over closes. monitor is "" for the job of a
// spec, where only the tab is left.
func (r *Repo) Follow(ctx context.Context, monitor string) error {
	var err error
	if monitor != "" {
		err = r.next(ctx, monitor)
	}

	select {
	case <-ctx.Done():
		return errors.Join(err, ctx.Err())
	case <-time.After(settles + time.Second):
	}

	return errors.Join(err, r.Settle(ctx))
}

// Run has a monitor look for work now, whether it is due or not, and also when it is off. It takes up what the
// developer dropped too. It returns what it found.
func (r *Repo) Run(ctx context.Context, monitor string) (book.Watch, error) {
	m, err := settings.ReadMonitor(ctx, r.git, monitor)
	if err != nil {
		return book.Watch{}, err
	}

	unlock, err := r.book.Lock(ctx, book.Looking(monitor))
	if err != nil {
		return book.Watch{}, err
	}

	defer unlock()

	err = r.book.Update(ctx, func(b *book.Book) error {
		b.Watch(m.Name).Dropped = nil
		return nil
	})
	if err != nil {
		return book.Watch{}, err
	}

	return r.look(ctx, m)
}

// Tick does all that is due, once. It goes on with sessions that were cut off, and has each monitor that is due look
// for work. Where another Tick is at it, this one leaves the work to it.
func (r *Repo) Tick(ctx context.Context) error {
	b, err := r.book.Read()
	if err == nil && !b.Ticks {
		err = r.book.Update(ctx, func(b *book.Book) error { b.Ticks = true; return nil })
	}

	if err != nil {
		return err
	}

	unlock, err := r.book.TryLock(ctx, book.Ticking())
	if err != nil || unlock == nil {
		return err
	}

	defer unlock()

	failed := []error{r.Settle(ctx), r.revive(ctx)}

	all, err := r.Monitors(ctx)
	failed = append(failed, err)
	for _, m := range all {
		// The check before this one may have taken minutes, in which the developer may have turned m off.
		b, err := r.book.Read()
		if err != nil {
			return errors.Join(append(failed, err)...)
		}

		if !b.On[m.Name] {
			continue
		}

		last := b.Watch(m.Name)
		if last.At.IsZero() && last.Met.IsZero() {
			last.Met = time.Now()

			err := r.book.Update(ctx, func(b *book.Book) error { b.Watch(m.Name).Met = last.Met; return nil })
			if err != nil {
				return errors.Join(append(failed, err)...)
			}
		}

		jobs, _, err := r.jobs(ctx) // a Rex that does not answer is no reason not to look
		if err != nil {
			return errors.Join(append(failed, err)...)
		}

		if !isDue(m, time.Now(), *last, jobs) {
			continue
		}

		if err := r.book.Relabel(book.Looking(m.Name)); err != nil {
			return errors.Join(append(failed, err)...)
		}

		if _, err := r.look(ctx, m); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", m.Name, err))
		}
	}

	return errors.Join(failed...)
}

// clean returns a checkout of kiln's own that holds what a commit does. id names it as the ID of a job does a worktree.
// Only one kiln at a time works there. What a killed kiln had started there is over by then.
func (r *Repo) clean(ctx context.Context, id, commit string) (git.Worktree, error) {
	tree := r.worktree(id)
	if err := shell.EndLeftovers(tree.Dir); err != nil {
		return tree, err
	}

	return tree, tree.Reset(ctx, commit)
}

// detach runs this kiln with other arguments, in a process that outlives this one and its terminal.
func (r *Repo) detach(args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	cmd := exec.Command(self, args...)
	cmd.Dir = r.Top
	// It does not end with the tab that this one may run in.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "KILN_BLOCK=") })
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}

	r.detached.Go(func() { _ = cmd.Wait() }) // now, since the board may stay open for weeks

	return nil
}

// look runs a monitor's check at main's tip, and starts sessions on what it finds. A look that was cut off before it
// started any never took place, so the next [Repo.Tick] looks again.
func (r *Repo) look(ctx context.Context, m settings.Monitor) (book.Watch, error) {
	// No session can start without the settings. A look would then be used up for nothing.
	if _, err := r.Config(ctx); err != nil {
		return book.Watch{}, err
	}

	b, err := r.book.Read()
	if err != nil {
		return book.Watch{}, err
	}

	tip, err := r.git.MainTip(ctx)
	if err != nil {
		return book.Watch{}, err
	}

	var items []string

	tree, failed := r.clean(ctx, ".main", git.Main)
	unchecked := failed != nil
	if unchecked {
		failed = fmt.Errorf("kiln could not check out main for the check: %w", failed)
	} else {
		items, failed = runCheck(ctx, m, tree.Dir, b.Watch(m.Name).Tip)
	}

	if ctx.Err() != nil {
		return book.Watch{}, ctx.Err()
	}

	now := book.Watch{At: time.Now(), What: book.Healthy}

	switch {
	case failed != nil:
		now.What, now.Note = book.Broken, failed.Error()
	case len(items) > 0:
		now.What, now.Note = book.Found, cmp.Or(summary(items), m.Name)
	}

	// The check may have taken minutes, so it is the jobs of now that count.
	jobs, _, err := r.jobs(ctx)
	if err != nil {
		return book.Watch{}, err
	}

	// A job that was there before the check keeps its item, even if it is gone since. The check saw main without its
	// work.
	for _, j := range b.Jobs() {
		if !slices.ContainsFunc(jobs, func(now JobNow) bool { return now.ID == j.ID }) {
			jobs = append(jobs, JobNow{Facts: j})
		}
	}

	var (
		next       []string
		left, more bool
	)

	err = r.book.Update(ctx, func(b *book.Book) error {
		// Sessions and the developer add to Dropped while the check runs, so it is the book's of now that counts.
		last := b.Watch(m.Name)
		gone := func(item string) bool { return failed == nil && !slices.Contains(items, item) }
		now.Tip = last.Tip
		now.Dropped = slices.DeleteFunc(last.Dropped, gone)
		now.Told = slices.DeleteFunc(last.Told, gone)
		next, left = pick(m, items, slices.Concat(now.Dropped, now.Told), jobs)
		more = left && m.Lines                    // the one session of a monitor without Lines may work for days
		now.More = more || m.Lines && next != nil // in case kiln is killed before it started them all
		*b.Watch(m.Name) = now

		return nil
	})
	if err != nil {
		return now, err
	}

	var told, given []string // given are the jobs of this look, where two items may make the same name

	taken := func(id string) bool {
		_, err := b.Job(id)
		return err == nil || slices.Contains(given, id)
	}

	for _, item := range next {
		task := taskFor(m, item, taken)
		given = append(given, task.ID)

		if _, err := r.start(ctx, task, m.Review); err != nil {
			on := cmp.Or(summary([]string{item}), m.Name)
			failed = errors.Join(failed, fmt.Errorf("no session could start on %s: %w", on, err))
			now.What, now.Note = book.Broken, failed.Error()

			continue
		}

		told = append(told, item)
	}

	// KILN_SINCE moves on only once sessions were told all that this look found. Until then, the next look finds it
	// again, and Told keeps it from starting on the same item twice. Without KILN_SINCE, an item that the check still
	// finds after its session is work again.
	err = r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		w := b.Watch(m.Name)
		w.What, w.Note = now.What, now.Note
		w.More = more || unchecked || ctx.Err() != nil && len(told) < len(next)

		switch {
		case !left && failed == nil:
			w.Tip, w.Told = tip, nil
		case strings.Contains(m.Check, "KILN_SINCE"):
			w.Told = append(w.Told, told...)
		}

		b.Log(book.Event{What: w.What, From: m.Name, Note: w.Note})
		now = *w

		return nil
	})

	return now, errors.Join(failed, err)
}

// next has a monitor that is on look again where its last look found more work than it could start.
func (r *Repo) next(ctx context.Context, monitor string) error {
	unlock, err := r.book.Lock(ctx, book.Looking(monitor))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	last := b.Watch(monitor)
	if !last.More || !b.On[monitor] {
		return nil
	}

	m, err := settings.ReadMonitor(ctx, r.git, monitor)
	if err != nil {
		return err
	}

	jobs, _, err := r.jobs(ctx)
	if err != nil || !isDue(m, time.Now(), *last, jobs) {
		return err
	}

	_, err = r.look(ctx, m)

	return err
}

// soon has [Repo.Follow] run for a job in a process of its own, since the session waits for this one.
func (r *Repo) soon(j *job.Facts) error {
	monitor := j.From
	if j.Spec {
		monitor = "" // though one may have the spec's name
	}

	return r.detach("tick", monitor)
}

// pick chooses the items to start on now, and passes over those in skip. more is true where it leaves some for later.
func pick(m settings.Monitor, items, skip []string, jobs []JobNow) (next []string, more bool) {
	free := freeSessions(m, jobs)

	for _, item := range items {
		taken := slices.Contains(skip, item)
		for _, j := range jobs {
			taken = taken || j.From == m.Name && j.Item == item
		}

		switch {
		case taken:
		case free > 0:
			next = append(next, item)
			free--
		default:
			more = true
		}
	}

	return next, more
}

func summary(items []string) string {
	first, _, _ := strings.Cut(items[0], "\n")
	if len(items) == 1 {
		return first
	}

	return fmt.Sprintf("%s, and %d more", first, len(items)-1)
}

// taskFor is what the job is for that works on an item. taken are the IDs in use.
func taskFor(m settings.Monitor, item string, taken func(id string) bool) job.Task {
	t := job.Task{ID: m.Name, From: m.Name, Item: item, Agent: m.Agent,
		Prompt: strings.ReplaceAll(m.Prompt, "{{found}}", item)}
	if m.Lines {
		t.ID = slug(m.Name, item, taken)
	}

	if report.MatchString(item) {
		t.Source = item
	}

	return t
}
