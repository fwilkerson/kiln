package shell

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// runs ends the name of the file beside a folder that says which command [Run] has there: its process, when that began,
// and its mark. It is gone once the command ended, so one that is left is of a kiln that was killed.
const runs = ".runs"

// process is a program that runs.
type process struct {
	id, parent, session int
	began               time.Time
}

// is tells whether p is the program that was seen before, and not another that has its number by now. ps may round the
// time.
func (p process) is(was process) bool {
	return p.id == was.id && p.began.Sub(was.began).Abs() <= 2*time.Second
}

// EndLeftovers ends all that a command left running in dir, where the kiln that ran it was killed. It returns once
// nothing of that runs.
func EndLeftovers(dir string) error {
	text, err := os.ReadFile(dir + runs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	words := append(strings.Fields(string(text)), make([]string, 7)...)
	root, _ := strconv.Atoi(words[0])

	began, err := time.Parse(time.ANSIC, strings.Join(words[1:6], " "))
	if mark := words[6]; root <= 1 || err != nil || mark == "" {
		return os.Remove(dir + runs) // the kiln was killed before the command began
	}

	all, err := processes()
	if err != nil {
		return err
	}

	// Another program may have the number by now. No session that it once named is left then.
	if p, ok := all[root]; ok && !p.is(process{id: root, began: began}) {
		root = 0
	}

	if err := endAll(root, words[6]); err != nil {
		return fmt.Errorf("an earlier run in %s: %w", dir, err)
	}

	return os.Remove(dir + runs)
}

// endAll kills all that a command started, and returns once nothing of it runs. That is each program in the session
// that root leads, unless root is 0, each that has the mark, and each that one of these started. It stops them first,
// so that none starts another meanwhile.
func endAll(root int, mark string) error {
	var failed error

	// others lack the mark. That stays so, and to read all environments again would take long.
	ended, others := map[int]process{}, map[int]process{}

	for more := true; more; {
		more = false

		all, err := processes()
		if err != nil {
			failed = err

			if root != 0 {
				_ = unix.Kill(-root, unix.SIGKILL) // its group is what can be found without ps
			}

			break
		}

		for id, p := range all {
			if _, known := ended[id]; known || others[id].is(p) {
				continue
			}

			if bytes.Contains(environment(id), []byte(mark)) {
				ended[id] = p
				_ = unix.Kill(id, unix.SIGSTOP) // it may have ended by itself
				more = true
			} else {
				others[id] = p
			}
		}

		for again := true; again; { // since a child may stand before its parent
			again = false

			for id, p := range all {
				_, known := ended[id]
				_, child := ended[p.parent]
				if known || !child && (root == 0 || p.session != root) {
					continue
				}

				ended[id] = p
				_ = unix.Kill(id, unix.SIGSTOP)
				more, again = true, true
			}
		}
	}

	for id := range ended {
		_ = unix.Kill(id, unix.SIGKILL)
	}

	for start := time.Now(); failed == nil; time.Sleep(20 * time.Millisecond) {
		all, err := processes()
		if err != nil {
			return err
		}

		maps.DeleteFunc(ended, func(id int, was process) bool { return !all[id].is(was) })

		if len(ended) == 0 {
			return nil
		}

		if time.Since(start) > 10*time.Second {
			return fmt.Errorf("%d programs that the command started do not end", len(ended))
		}
	}

	return failed
}

// processes lists what runs, by number. It leaves out what ended and only waits for its parent to hear so.
func processes() (map[int]process, error) {
	cmd := exec.Command("/bin/ps", "-A", "-o", "pid=,ppid=,stat=,lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}

	all := map[int]process{}

	for line := range strings.Lines(string(out)) {
		words := strings.Fields(line)
		if len(words) < 8 || strings.HasPrefix(words[2], "Z") {
			continue
		}

		var (
			p   process
			bad [3]error
		)

		p.id, bad[0] = strconv.Atoi(words[0])
		p.parent, bad[1] = strconv.Atoi(words[1])

		p.began, bad[2] = time.Parse(time.ANSIC, strings.Join(words[3:8], " "))
		if errors.Join(bad[:]...) == nil && p.id > 1 {
			p.session, _ = unix.Getsid(p.id) // ps does not tell it on macOS. The program may be gone by now
			all[p.id] = p
		}
	}

	return all, nil
}
