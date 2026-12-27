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

	"github.com/fwilkerson/kiln/internal/rex"
)

// job is the job that works on an item, and enters its ID in jobs.
func (m Monitor) job(item string, jobs map[string]*Job) Job {
	id := m.Name
	if m.Lines {
		id = slug(m.Name, item, func(id string) bool { return jobs[id] != nil })
	}

	j := Job{ID: id, From: m.Name, Item: item, Agent: m.Agent, Prompt: strings.ReplaceAll(m.Prompt, "{{found}}", item)}
	jobs[id] = &j
	return j
}

// pick chooses the items to start on now, and passes over those in skip. more is true where it leaves some for later.
func (m Monitor) pick(items, skip []string, jobs map[string]*Job) (next []string, more bool) {
	free := m.free(jobs)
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
func (r *Repo) Run(ctx context.Context, monitor string) (Watch, error) {
	m, err := r.monitor(ctx, monitor)
	if err != nil {
		return Watch{}, err
	}

	unlock, err := r.claim(ctx, "tick.lock", lookOf(monitor))
	if err != nil {
		return Watch{}, err
	}

	defer unlock()

	err = r.update(ctx, func(b *book) error {
		b.watch(m.Name).Dropped = nil
		return nil
	})
	if err != nil {
		return Watch{}, err
	}

	return r.look(ctx, m)
}

// Tick does all that is due, once. It goes on with sessions that were cut off, and has each monitor that is due look
// for work. Where another Tick is at it, this one leaves the work to it.
func (r *Repo) Tick(ctx context.Context) error {
	b, err := r.read()
	if err == nil && !b.Ticks {
		err = r.update(ctx, func(b *book) error { b.Ticks = true; return nil })
	}

	if err != nil {
		return err
	}

	unlock, err := r.tryClaim(ctx, "tick.lock", "kiln tick")
	if err != nil || unlock == nil {
		return err
	}

	defer unlock()

	failed := []error{r.Settle(ctx), r.revive(ctx)}
	all, err := r.Monitors(ctx)
	failed = append(failed, err)
	for _, m := range all {
		// The check before this one may have taken minutes, in which the developer may have turned m off.
		b, err := r.read()
		if err != nil {
			return errors.Join(append(failed, err)...)
		}

		if !b.On[m.Name] {
			continue
		}

		last := b.watch(m.Name)
		if last.At.IsZero() && last.Met.IsZero() {
			last.Met = time.Now()
			err := r.update(ctx, func(b *book) error { b.watch(m.Name).Met = last.Met; return nil })
			if err != nil {
				return errors.Join(append(failed, err)...)
			}
		}

		if r.asking(ctx, m, b.Jobs); !m.due(time.Now(), *last, b.Jobs) {
			continue
		}

		if err := r.does("tick.lock", lookOf(m.Name)); err != nil {
			return errors.Join(append(failed, err)...)
		}

		if _, err := r.look(ctx, m); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", m.Name, err))
		}
	}

	return errors.Join(failed...)
}

// asking marks the jobs of a monitor whose sessions ask the developer something, since those hold up no other. A Rex
// that does not answer is no reason not to look.
func (r *Repo) asking(ctx context.Context, m Monitor, jobs map[string]*Job) {
	var at []*Job
	for _, j := range jobs {
		if j.From == m.Name && j.State == Working && j.Block != "" {
			at = append(at, j)
		}
	}

	if len(at) == 0 {
		return
	}

	programs, _ := r.rex.All(ctx)
	for _, j := range at {
		for _, p := range programs {
			if p.Block == j.Block && p.State == rex.Blocked {
				j.State = Asks
			}
		}
	}
}

// clean returns a checkout of kiln's own that holds what a commit does. id names it as the ID of a job does a worktree.
// A kiln or a command that was killed may have left it so that git no longer works there. It then makes a new one. What
// a killed kiln had started there is over by then.
func (r *Repo) clean(ctx context.Context, id, commit string) (dir string, err error) {
	dir = r.Tree(id)
	if err := over(ctx, dir); err != nil {
		return "", err
	}

	if r.has(id) {
		// Only one kiln at a time works there, so a lock is one that a killed git left. Without the first command, the
		// second writes a file anew that only looks changed, and tools then take it for new.
		_, _ = gitNow(ctx, dir, "update-index", "-q", "--refresh")
		_, err := gitNow(ctx, dir, "checkout", "--quiet", "--force", "--detach", commit)
		if err == nil {
			// Files that git ignores stay, such as installed packages.
			_, err = gitNow(ctx, dir, "clean", "-ffdq")
		}

		if err == nil || ctx.Err() != nil {
			return dir, err
		}
	}

	if err := r.clear(ctx, id); err != nil {
		return "", err
	}

	if err := r.hideWork(); err != nil {
		return "", err
	}

	_, err = git(ctx, r.Top, "worktree", "add", "--force", "--detach", dir, commit)
	return dir, err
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

	go func() { _ = cmd.Wait() }() // the board may stay open for weeks
	return nil
}

// look runs a monitor's check at main's tip, and starts sessions on what it finds. A look that was cut off before it
// started any never took place, so the next [Repo.Tick] looks again.
func (r *Repo) look(ctx context.Context, m Monitor) (Watch, error) {
	// No session can start without the settings. A look would then be used up for nothing.
	if _, err := r.Config(ctx); err != nil {
		return Watch{}, err
	}

	b, err := r.read()
	if err != nil {
		return Watch{}, err
	}

	tip, err := r.tip(ctx)
	if err != nil {
		return Watch{}, err
	}

	var items []string
	dir, failed := r.clean(ctx, ".main", trunkRef)
	unchecked := failed != nil
	if unchecked {
		failed = fmt.Errorf("kiln could not check out main for the check: %w", failed)
	} else {
		items, failed = m.look(ctx, dir, b.watch(m.Name).Tip)
	}

	if ctx.Err() != nil {
		return Watch{}, ctx.Err()
	}

	now := Watch{At: time.Now(), What: Healthy}
	switch {
	case failed != nil:
		now.What, now.Note = Broken, failed.Error()
	case len(items) > 0:
		now.What, now.Note = Found, cmp.Or(summary(items), m.Name)
	}

	// A job that was there before the check keeps its item, even if it ended since. The check saw main without its
	// work.
	jobs := b.Jobs
	r.asking(ctx, m, jobs)
	var next []string
	var left, more bool
	err = r.update(ctx, func(b *book) error {
		// Sessions and the developer add to Dropped while the check runs, so it is the book's of now that counts.
		last := b.watch(m.Name)
		gone := func(item string) bool { return failed == nil && !slices.Contains(items, item) }
		now.Tip = last.Tip
		now.Dropped = slices.DeleteFunc(last.Dropped, gone)
		now.Told = slices.DeleteFunc(last.Told, gone)
		next, left = m.pick(items, slices.Concat(now.Dropped, now.Told), jobs)
		more = left && m.Lines                    // the one session of a monitor without Lines may work for days
		now.More = more || m.Lines && next != nil // in case kiln is killed before it started them all
		b.Monitors[m.Name] = &now
		return nil
	})
	if err != nil {
		return now, err
	}

	var told []string
	for _, item := range next {
		if _, err := r.start(ctx, m.job(item, jobs), m.Review); err != nil {
			on := cmp.Or(summary([]string{item}), m.Name)
			failed = errors.Join(failed, fmt.Errorf("no session could start on %s: %w", on, err))
			now.What, now.Note = Broken, failed.Error()
			continue
		}

		told = append(told, item)
	}

	// KILN_SINCE moves on only once sessions were told all that this look found. Until then, the next look finds it
	// again, and Told keeps it from starting on the same item twice. Without KILN_SINCE, an item that the check still
	// finds after its session is work again.
	err = r.update(context.WithoutCancel(ctx), func(b *book) error {
		w := b.watch(m.Name)
		w.What, w.Note = now.What, now.Note
		w.More = more || unchecked || ctx.Err() != nil && len(told) < len(next)
		switch {
		case !left && failed == nil:
			w.Tip, w.Told = tip, nil
		case strings.Contains(m.Check, "KILN_SINCE"):
			w.Told = append(w.Told, told...)
		}

		b.log(Event{What: w.What, From: m.Name, Note: w.Note})
		now = *w
		return nil
	})

	return now, errors.Join(failed, err)
}

// next has a monitor that is on look again where its last look found more work than it could start.
func (r *Repo) next(ctx context.Context, monitor string) error {
	unlock, err := r.claim(ctx, "tick.lock", lookOf(monitor))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.read()
	if err != nil {
		return err
	}

	last := b.Monitors[monitor]
	if last == nil || !last.More || !b.On[monitor] {
		return nil
	}

	m, err := r.monitor(ctx, monitor)
	if err != nil {
		return err
	}

	if r.asking(ctx, m, b.Jobs); !m.due(time.Now(), *last, b.Jobs) {
		return nil
	}

	_, err = r.look(ctx, m)
	return err
}

// soon has [Repo.Follow] run for a job in a process of its own, since the session waits for this one.
func (r *Repo) soon(j *Job) error {
	monitor := j.From
	if j.Spec {
		monitor = "" // though one may have the spec's name
	}

	return r.detach("tick", monitor)
}

// lookOf is what a kiln does that holds tick.lock for a monitor.
func lookOf(monitor string) string { return "the look of " + monitor }

func summary(items []string) string {
	first, _, _ := strings.Cut(items[0], "\n")
	if len(items) == 1 {
		return first
	}

	return fmt.Sprintf("%s, and %d more", first, len(items)-1)
}
