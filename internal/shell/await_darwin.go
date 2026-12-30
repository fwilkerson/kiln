package shell

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// awaitEnd returns once a program that this kiln started has ended, but does not reap it. So no other program can get
// its number before exec.Cmd.Wait is called. It does without waitid, which Linux has here, since that of macOS also
// returns where the program is only suspended.
func awaitEnd(id int) error {
	queue, err := unix.Kqueue()
	if err != nil {
		return fmt.Errorf("kqueue: %w", err)
	}

	defer unix.Close(queue)

	end := unix.Kevent_t{Fflags: unix.NOTE_EXIT}
	unix.SetKevent(&end, id, unix.EVFILT_PROC, unix.EV_ADD)

	if _, err := unix.Kevent(queue, []unix.Kevent_t{end}, nil, nil); errors.Is(err, unix.ESRCH) {
		return nil // it had ended before
	} else if err != nil {
		return fmt.Errorf("kevent: %w", err)
	}

	for {
		_, err := unix.Kevent(queue, nil, make([]unix.Kevent_t, 1), nil)
		if err == nil {
			return nil
		}

		if !errors.Is(err, unix.EINTR) {
			return fmt.Errorf("kevent: %w", err)
		}
	}
}
