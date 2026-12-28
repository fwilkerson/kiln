package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/launchd"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Off keeps a monitor from looking by itself until [Repo.On]. With no name, none looks, and launchd no longer runs kiln
// tick, also where kiln cannot change its book. [Repo.Run] still has a monitor look.
func (r *Repo) Off(ctx context.Context, monitor string) error {
	if err := r.book.MakeDir(); err != nil { // which Find leaves to be made
		return err
	}

	unlock, err := r.book.Lock(ctx, book.Scheduling())
	if err == nil {
		defer unlock()
	}

	if monitor == "" {
		none := func(b *book.Book) error { clear(b.On); return nil }
		return errors.Join(err, r.book.Update(ctx, none), inWords(r.ticking().Stop(ctx)))
	}

	if err != nil {
		return err
	}

	if _, err := settings.ReadMonitor(ctx, r.git, monitor); err != nil {
		return err
	}

	return r.book.Update(ctx, func(b *book.Book) error { delete(b.On, monitor); return nil })
}

// On has a monitor look by itself whenever it is due, and launchd run this kiln for it. With no name, it does so for
// each monitor that main holds now. Where launchd does not run kiln, it turns none on.
func (r *Repo) On(ctx context.Context, monitor string) error {
	all, bad := r.Monitors(ctx)
	if monitor != "" {
		m, err := settings.ReadMonitor(ctx, r.git, monitor)
		if err != nil {
			return err
		}

		all, bad = []settings.Monitor{m}, nil
	}

	unlock, err := r.book.Lock(ctx, book.Scheduling()) // or one On would undo what another has launchd do
	if err != nil {
		return err
	}

	defer unlock()

	// The book comes first. A board that quits in the meantime then leaves them on if launchd runs kiln, and else off.
	var was map[string]bool

	err = r.book.Update(ctx, func(b *book.Book) error {
		was = maps.Clone(b.On)
		for _, m := range all {
			b.On[m.Name] = true
		}

		return nil
	})
	if err != nil {
		return err
	}

	if err := r.schedule(ctx); err != nil {
		undo := func(b *book.Book) error { b.On = was; return nil }
		return errors.Join(err, r.book.Update(context.WithoutCancel(ctx), undo))
	}

	return bad
}

// schedule has launchd run kiln tick, and returns once one began. Where none begins, nothing of it is left.
func (r *Repo) schedule(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	forget := func() error {
		return r.book.Update(ctx, func(b *book.Book) error { b.Ticked = false; return nil })
	}
	began := func() (bool, error) {
		b, err := r.book.Read()
		return err == nil && b.Ticked, err
	}

	job := r.ticking()
	job.Kiln = self

	return inWords(job.Start(ctx, forget, began))
}

// scheduled is whether launchd runs kiln tick, and one began since it was told to.
func (r *Repo) scheduled(ctx context.Context, b *book.Book) bool {
	return b.Ticked && r.ticking().Runs(ctx)
}

// ticking is kiln tick as launchd is to run it for this repository.
func (r *Repo) ticking() launchd.Job {
	sum := fnv.New32a()
	sum.Write([]byte(r.Top))

	return launchd.Job{
		Label:   fmt.Sprintf("dev.kiln.tick.%s.%08x", r.name(), sum.Sum32()),
		Command: "tick",
		Dir:     r.Top,
		Every:   5 * time.Minute,
		Log:     r.book.TickLog(),
	}
}

// inWords puts an error of launchd's in words for the developer.
func inWords(err error) error {
	if errors.Is(err, launchd.ErrNotMac) {
		return errors.New("a monitor looks by itself only on macOS, where launchd runs kiln")
	}

	if none, ok := errors.AsType[*launchd.NotBegun](err); ok {
		return errors.Join(fmt.Errorf("launchd took kiln tick, but none began. It printed: %s",
			cmp.Or(plain.Tail(none.Printed, 10), "nothing")), none.Err)
	}

	return err
}
