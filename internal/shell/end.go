package shell

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Mark is a variable for the environment of a program, as "NAME=value". What that program starts inherits it. So the
// mark finds all of that, also where the program that started it is gone.
type Mark string

// NewMark makes a mark that nothing has yet.
func NewMark() Mark { return Mark("STARTED_BY_KILN_" + rand.Text() + "=1") }

// EndAll ends each program that has the mark, and each that one of these started. It returns once none of them runs.
// The tests of kiln's own program end with it what they started.
func (m Mark) EndAll() error { return endAll(0, m) }

// noteSuffix, after the path of a folder, names the file that notes which command [Run] has there: its process, when
// that began, and its mark. Run deletes the file once the command ended, so one that is left is of a kiln that was
// killed, or of a command that kiln cut off and could not end whole.
const noteSuffix = ".runs"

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

// endAll ends all that a command started, and returns once nothing of it runs. That is each program in the session that
// root leads, unless root is 0, each that has the mark, and each that one of these started. It asks them first, since a
// git that is killed leaves its locks behind, in the developer's repository too, and kills what is left after a second.
func endAll(root int, mark Mark) error {
	found := map[int]process{}

	for _, by := range []struct {
		signal unix.Signal
		wait   time.Duration
	}{{unix.SIGTERM, time.Second}, {unix.SIGKILL, 10 * time.Second}} {
		paused, err := pauseAll(root, mark, found)
		if err != nil {
			by.signal = unix.SIGKILL // there may be no second look

			if root != 0 {
				_ = unix.Kill(-root, by.signal) // its group is what can be found without ps
			}
		}

		for id := range paused {
			_ = unix.Kill(id, by.signal)
		}

		for id := range paused {
			_ = unix.Kill(id, unix.SIGCONT)
		}

		if err != nil {
			return err
		}

		for start := time.Now(); len(paused) > 0; time.Sleep(20 * time.Millisecond) {
			all, err := processes()
			if err != nil {
				return err
			}

			maps.DeleteFunc(paused, func(id int, was process) bool { return !all[id].is(was) })

			if time.Since(start) < by.wait {
				continue
			}

			if by.signal == unix.SIGKILL && len(paused) > 0 {
				return fmt.Errorf("programs that it started do not end: %v", slices.Sorted(maps.Keys(paused)))
			}

			break
		}
	}

	return nil
}

// endLeftovers ends all that a command left running in dir, where the kiln that ran it was killed. It returns once
// nothing of that runs.
func endLeftovers(dir string) error {
	text, err := os.ReadFile(dir + noteSuffix)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	words := append(strings.Fields(string(text)), make([]string, 7)...)
	root, _ := strconv.Atoi(words[0])

	began, err := time.Parse(time.ANSIC, strings.Join(words[1:6], " "))
	if mark := Mark(words[6]); root <= 1 || err != nil || mark == "" {
		return os.Remove(dir + noteSuffix) // the kiln was killed before the command began
	}

	all, err := processes()
	if err != nil {
		return err
	}

	// Another program may have the number by now. No session that it once named is left then.
	if p, ok := all[root]; ok && !p.is(process{id: root, began: began}) {
		root = 0
	}

	if err := endAll(root, Mark(words[6])); err != nil {
		return fmt.Errorf("an earlier run in %s: %w", dir, err)
	}

	return os.Remove(dir + noteSuffix)
}

// pauseAll suspends all that [endAll] is to end, with SIGSTOP, so that none of it starts another program before it gets
// its signal. It returns what it suspended, and adds that to found, which holds what earlier calls suspended. A program
// whose parent is in found is suspended too, even if that parent is gone.
func pauseAll(root int, mark Mark, found map[int]process) (paused map[int]process, err error) {
	paused = map[int]process{}

	for more := true; more; {
		more = false

		all, err := processes()
		if err != nil {
			return paused, err
		}

		pause := func(p process) {
			found[p.id], paused[p.id], more = p, p, true
			_ = unix.Kill(p.id, unix.SIGSTOP) // it may have ended by itself
		}

		for id, p := range all {
			if _, is := paused[id]; !is && (found[id].is(p) || root != 0 && p.session == root ||
				bytes.Contains(environment(id), []byte(mark))) {
				pause(p)
			}
		}

		for again := true; again; { // since a child may stand before its parent
			again = false

			for id, p := range all {
				_, is := paused[id]
				if _, child := found[p.parent]; child && !is {
					pause(p)

					again = true
				}
			}
		}
	}

	return paused, nil
}

// processes lists what runs, by number. It leaves out what ended and only waits for its parent to hear so, and this
// kiln, which may itself be what a command started.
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
		if errors.Join(bad[:]...) == nil && p.id > 1 && p.id != os.Getpid() {
			p.session, _ = unix.Getsid(p.id) // ps does not tell it on macOS. The program may be gone by now
			all[p.id] = p
		}
	}

	return all, nil
}
