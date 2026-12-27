package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// Follow does what is left once a job of a monitor is no longer at work. The monitor goes on with what its last look
// could not start, and a minute later the tab of a job that is over closes. It starts nothing else, since the developer
// may not have the monitors on.
func (r *Repo) Follow(ctx context.Context, monitor string) error {
	err := r.next(ctx, monitor)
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

	unlock, err := lock(ctx, r.path("tick.lock"))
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
	unlock, err := tryLock(ctx, r.path("tick.lock"))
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

		if b.Off[m.Name] {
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

		if asking(ctx, m, b.Jobs); !m.due(time.Now(), *last, b.Jobs) {
			continue
		}

		if _, err := r.look(ctx, m); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", m.Name, err))
		}
	}

	return errors.Join(failed...)
}

// clean returns a checkout that holds what main's tip does, for checks to run in.
func (r *Repo) clean(ctx context.Context) (dir string, err error) {
	dir = filepath.Join(r.Top, work, ".main")
	if _, err := os.Stat(dir); err != nil {
		if err := r.hideWork(); err != nil {
			return "", err
		}

		_, err = git(ctx, r.Top, "worktree", "add", "--force", "--detach", dir, trunkRef)
		return dir, err
	}

	if _, err := git(ctx, dir, "checkout", "--quiet", "--force", "--detach", trunkRef); err != nil {
		return "", err
	}

	// Files that git ignores stay, such as installed packages.
	_, err = git(ctx, dir, "clean", "-ffdq")
	return dir, err
}

// look runs a monitor's check at main's tip, and starts sessions on what it finds.
func (r *Repo) look(ctx context.Context, m Monitor) (Watch, error) {
	// No session can start without the settings. A look would then be used up for nothing.
	if _, err := r.Config(ctx); err != nil {
		return Watch{}, err
	}

	b, err := r.read()
	if err != nil {
		return Watch{}, err
	}

	last := b.watch(m.Name)
	tip, err := r.tip(ctx)
	if err != nil {
		return Watch{}, err
	}

	dir, err := r.clean(ctx)
	if err != nil {
		return Watch{}, err
	}

	items, broken := m.look(ctx, dir, last.Tip)
	now := Watch{At: time.Now(), What: Healthy, Tip: last.Tip}
	switch {
	case broken != nil:
		now.What, now.Note = Broken, broken.Error()
	case len(items) > 0:
		now.What, now.Note = Found, cmp.Or(summary(items), m.Name)
	}

	// A job that was there before the check keeps its item, even if it ended since. The check saw main without its
	// work.
	jobs := b.Jobs
	asking(ctx, m, jobs)
	var next []string
	var more bool
	err = r.update(ctx, func(b *book) error {
		// Sessions and the developer add to Dropped while the check runs, so it is the book's of now that counts.
		gone := func(item string) bool { return broken == nil && !slices.Contains(items, item) }
		now.Dropped = slices.DeleteFunc(b.watch(m.Name).Dropped, gone)
		now.Told = slices.DeleteFunc(b.watch(m.Name).Told, gone)
		next, more = m.pick(items, slices.Concat(now.Dropped, now.Told), jobs)
		now.More = more && m.Lines // the one session of a monitor without Lines may work for days
		b.Monitors[m.Name] = &now
		b.log(Event{What: now.What, From: m.Name, Note: now.Note})
		return nil
	})
	if err != nil {
		return now, err
	}

	var failed []error
	var told []string
	for _, item := range next {
		_, err := r.start(ctx, m.job(item, jobs), m.Review)
		if failed = append(failed, err); err == nil {
			told = append(told, item)
		}
	}

	if broken != nil {
		return now, errors.Join(append(failed, broken)...)
	}

	// KILN_SINCE moves on only once sessions were told all that this look found. Until then, the next look finds it
	// again, and Told keeps it from starting on the same item twice. Without KILN_SINCE, an item that the check still
	// finds after its session is work again.
	failed = append(failed, r.update(ctx, func(b *book) error {
		w := b.watch(m.Name)
		switch {
		case !more && len(told) == len(next):
			w.Tip, w.Told = tip, nil
		case strings.Contains(m.Check, "KILN_SINCE"):
			w.Told = append(w.Told, told...)
		}

		now = *w
		return nil
	}))

	return now, errors.Join(failed...)
}

// next has a monitor look again where its last look found more work than it could start.
func (r *Repo) next(ctx context.Context, monitor string) error {
	unlock, err := lock(ctx, r.path("tick.lock"))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.read()
	if err != nil {
		return err
	}

	last := b.Monitors[monitor]
	if last == nil || !last.More || b.Off[monitor] {
		return nil
	}

	m, err := r.monitor(ctx, monitor)
	if err != nil {
		return err
	}

	if asking(ctx, m, b.Jobs); !m.due(time.Now(), *last, b.Jobs) {
		return nil
	}

	_, err = r.look(ctx, m)
	return err
}

// soon has [Repo.Follow] run in a process of its own, since the session waits for this one.
func (r *Repo) soon(monitor string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	cmd := exec.Command(self, "tick", monitor)
	cmd.Dir = r.Top
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// asking marks the jobs of a monitor whose sessions ask the developer something, since those hold up no other. A Rex
// that does not answer is no reason not to look.
func asking(ctx context.Context, m Monitor, jobs map[string]*Job) {
	var at []*Job
	for _, j := range jobs {
		if j.From == m.Name && j.State == Working && j.Block != "" {
			at = append(at, j)
		}
	}

	if len(at) == 0 {
		return
	}

	programs, _ := rex.All(ctx)
	for _, j := range at {
		for _, p := range programs {
			if p.Block == j.Block && p.State == rex.Blocked {
				j.State = Asks
			}
		}
	}
}

func summary(items []string) string {
	first, _, _ := strings.Cut(items[0], "\n")
	if len(items) == 1 {
		return first
	}

	return fmt.Sprintf("%s, and %d more", first, len(items)-1)
}
