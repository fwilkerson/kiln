package book

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// Act is what a kiln is about to do, and no other may do meanwhile.
type Act struct {
	file string
	// what tells others what they wait for. It is "" where that takes seconds at most.
	what string
}

// Held is whether a kiln holds the lock for an act.
func (s *Store) Held(a Act) (bool, error) {
	f, err := os.OpenFile(s.path(a.file), os.O_CREATE|os.O_RDWR, 0o600)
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

// Lock takes the lock for an act, and waits for it until ctx ends. Where another kiln may hold it for an hour, the
// function given to [New] is told what that one does.
func (s *Store) Lock(ctx context.Context, a Act) (unlock func(), err error) {
	if a.what == "" {
		return lock(ctx, s.path(a.file))
	}

	told := ""

	for {
		unlock, err := s.TryLock(ctx, a)
		if err != nil || unlock != nil {
			return unlock, err
		}

		by, err := os.ReadFile(s.path(a.file))
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // the lock of a job goes with it
			return nil, err
		}

		if told != string(by) && len(by) > 0 && s.waits != nil {
			s.waits(a.what + " waits for " + string(by))
		}

		told = string(by)
	}
}

// Relabel has a lock say that the kiln which holds it does this act from now on. The caller holds it, for another act
// that locks the same.
func (s *Store) Relabel(a Act) error {
	return os.WriteFile(s.path(a.file), []byte(a.what+", which began at "+time.Now().Format("15:04")), 0o600)
}

// RemoveFiles deletes the locks of a job that is about to go, and its status line.
func (s *Store) RemoveFiles(job string) error {
	for _, file := range []string{landLock(job), resumeLock(job), statusFile(job)} {
		if err := os.Remove(s.path(file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	return nil
}

// TryLock is [Store.Lock] for a caller that does not wait. It returns no unlock where another kiln holds the lock.
func (s *Store) TryLock(ctx context.Context, a Act) (unlock func(), err error) {
	soon, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	unlock, err = lock(soon, s.path(a.file))
	if err != nil && soon.Err() != nil && ctx.Err() == nil {
		return nil, nil
	}

	if err != nil || a.what == "" {
		return unlock, err
	}

	if err := s.Relabel(a); err != nil {
		unlock()
		return nil, err
	}

	return unlock, nil
}

// Coordinating is to run the coordinator in a tab of the developer's, until it ends.
func Coordinating() Act { return Act{file: "coordinator.lock"} }

// EndingTurn is to judge what a job's session left as it ended its turn, and to land it. It locks what [Landing] does.
func EndingTurn(job string) Act { return Act{landLock(job), "the end of a turn of " + job} }

// Landing is to go on with the landing of a job.
func Landing(job string) Act { return Act{landLock(job), "the landing of " + job} }

// Looking is to have a monitor look for work. It locks what [Ticking] does.
func Looking(monitor string) Act { return Act{tickLock, "the look of " + monitor} }

// MovingMain is to work in the checkout where work passes the gate, and to move main, for a job.
func MovingMain(job string) Act { return Act{"land.lock", "the landing of " + job} }

// MovingTabs is to open or close the tabs of jobs, with their worktrees, or to open the coordinator's.
func MovingTabs() Act { return Act{file: "tabs.lock"} }

// Resuming is to go on with a job that another kiln left on its way to main, and to tell its session what comes of it.
func Resuming(job string) Act { return Act{file: resumeLock(job)} }

// Scheduling is to change what launchd runs.
func Scheduling() Act { return Act{file: "launchd.lock"} }

// TellingUnheard is to tell the coordinator what it has yet to hear.
func TellingUnheard() Act { return Act{file: "news.lock"} }

// Ticking is to do all that is due.
func Ticking() Act { return Act{tickLock, "kiln tick"} }

// tickLock is the lock of both [Ticking] and [Looking].
const tickLock = "tick.lock"

func landLock(job string) string { return "land-" + job + ".lock" }

// lock takes the lock file at path, and waits for it until ctx ends. The lock goes when the process does.
func lock(ctx context.Context, path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	for {
		if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
			return func() { f.Close() }, nil
		}

		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("another kiln holds %s: %w", path, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func resumeLock(job string) string { return "resume-" + job + ".lock" }
