package kiln

import (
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
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/monitor"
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
		err = r.lookForRest(ctx, monitor)
	}

	select {
	case <-ctx.Done():
		return errors.Join(err, ctx.Err())
	case <-time.After(lingerTime + time.Second):
	}

	return errors.Join(err, r.Settle(ctx))
}

// Tick does all that is due, once. It goes on with sessions that were cut off, and has each monitor that is due look
// for work. Where another Tick is at it, this one leaves the work to it.
func (r *Repo) Tick(ctx context.Context) error {
	b, err := r.book.Read()
	if err == nil && !b.Ticked {
		err = r.book.Update(ctx, func(b *book.Book) error { b.Ticked = true; return nil })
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

		if !monitor.Due(m, time.Now(), *last, jobsOf(m.Name, jobs)) {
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

// detach runs this kiln with other arguments, in a process that outlives this one and its terminal.
func (r *Repo) detach(args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	cmd := exec.Command(self, args...)
	cmd.Dir = r.Top
	// It does not end with the tab that this one may run in.
	cmd.Env = slices.DeleteFunc(slices.Clone(r.env), func(v string) bool { return strings.HasPrefix(v, "KILN_BLOCK=") })
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}

	r.detached.Go(func() { _ = cmd.Wait() }) // now, since the board may stay open for weeks

	return nil
}

// detachFollow has [Repo.Follow] run for a job in a process of its own, since the session waits for this one.
func (r *Repo) detachFollow(j *job.Facts) error {
	monitor := j.From
	if j.Spec {
		monitor = "" // though one may have the spec's name
	}

	return r.detach("tick", monitor)
}
