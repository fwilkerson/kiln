package shell

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// runs ends the name of the file beside a folder that says which command [Run] has there: its process, and when that
// began. It is gone once the command ended, so one that is left is of a kiln that was killed.
const runs = ".runs"

// process is a program that runs.
type process struct {
	id, parent, group int
	began             time.Time
}

// EndLeftovers ends all that a command left running in dir, where the kiln that ran it was killed. It returns once
// nothing of that runs.
func EndLeftovers(ctx context.Context, dir string) error {
	text, err := os.ReadFile(dir + runs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	id, began, _ := strings.Cut(strings.TrimSpace(string(text)), " ")

	root, _ := strconv.Atoi(id)
	at, err := time.Parse(time.ANSIC, strings.TrimSpace(began))
	if root <= 1 || err != nil {
		return os.Remove(dir + runs) // the kiln was killed before the command began
	}

	all, err := processes()
	if err != nil {
		return err
	}

	// Another program may have the number by now. No group that it once named is left then. ps may round the time.
	if p, ok := all[root]; ok && p.began.Sub(at).Abs() > 2*time.Second {
		return os.Remove(dir + runs)
	}

	ended, err := endAll(root)
	if err != nil {
		return err
	}

	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if all, err = processes(); err != nil {
			return err
		}

		left := 0

		for id, was := range ended {
			if now, ok := all[id]; ok && now.began.Sub(was.began).Abs() <= 2*time.Second {
				left++
			}
		}

		switch {
		case left == 0:
			return os.Remove(dir + runs)
		case ctx.Err() != nil:
			return ctx.Err()
		case time.Since(start) > 10*time.Second:
			return fmt.Errorf("%d programs that an earlier run started in %s do not end", left, dir)
		}
	}
}

// endAll kills a process, its group, and all that these started, also in groups of their own, as mise does with each
// task. It stops each of them first, so that none starts another meanwhile.
func endAll(root int) (ended map[int]process, err error) {
	ended = map[int]process{}

	for more := true; more; {
		more = false

		all, err := processes()
		if err != nil {
			return ended, errors.Join(err, unix.Kill(-root, unix.SIGKILL))
		}

		for again := true; again; { // since a child may stand before its parent
			again = false

			for id, p := range all {
				_, known := ended[id]
				_, child := ended[p.parent]
				if known || id != root && p.group != root && !child {
					continue
				}

				ended[id] = p
				_ = unix.Kill(id, unix.SIGSTOP) // it may have ended by itself
				more, again = true, true
			}
		}
	}

	for id := range ended {
		_ = unix.Kill(id, unix.SIGKILL)
	}

	return ended, nil
}

// processes lists what runs, by number. It leaves out what ended and only waits for its parent to hear so.
func processes() (map[int]process, error) {
	cmd := exec.Command("/bin/ps", "-A", "-o", "pid=,ppid=,pgid=,stat=,lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}

	all := map[int]process{}

	for line := range strings.Lines(string(out)) {
		words := strings.Fields(line)
		if len(words) < 9 || strings.HasPrefix(words[3], "Z") {
			continue
		}

		var (
			p   process
			bad [4]error
		)

		p.id, bad[0] = strconv.Atoi(words[0])
		p.parent, bad[1] = strconv.Atoi(words[1])

		p.group, bad[2] = strconv.Atoi(words[2])
		p.began, bad[3] = time.Parse(time.ANSIC, strings.Join(words[4:9], " "))
		if errors.Join(bad[:]...) == nil && p.id > 1 {
			all[p.id] = p
		}
	}

	return all, nil
}
