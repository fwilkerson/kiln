package shell

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// awaitEnd returns once a program that this kiln started has ended, and leaves its number taken until kiln waits for
// it.
func awaitEnd(id int) error {
	for {
		err := unix.Waitid(unix.P_PID, id, nil, unix.WEXITED|unix.WNOWAIT, nil)
		if err == nil {
			return nil
		}

		if !errors.Is(err, unix.EINTR) {
			return fmt.Errorf("waitid: %w", err)
		}
	}
}
