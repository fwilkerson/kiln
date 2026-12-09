package scenariotest

import (
	"errors"
	"syscall"
)

// watchExit waits on kqueue until the process pid exits. It answers nil once the process has exited, or when no
// process has that ID. It answers an error when kqueue can't watch the process.
func watchExit(pid int) error {
	kq, err := syscall.Kqueue()
	if err != nil {
		return err
	}

	defer syscall.Close(kq)
	var watch syscall.Kevent_t
	syscall.SetKevent(&watch, pid, syscall.EVFILT_PROC, syscall.EV_ADD|syscall.EV_ONESHOT)
	watch.Fflags = syscall.NOTE_EXIT
	events := make([]syscall.Kevent_t, 1)
	for {
		n, err := syscall.Kevent(kq, []syscall.Kevent_t{watch}, events, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case err != nil:
			return err
		case n == 1 && events[0].Flags&syscall.EV_ERROR != 0:
			// kevent reports a failed watch as an event, when its list has room for one. ESRCH means the process
			// has ended.
			if errno := syscall.Errno(events[0].Data); !errors.Is(errno, syscall.ESRCH) {
				return errno
			}
		}

		return nil
	}
}
