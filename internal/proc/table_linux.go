package proc

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// list reads every process kiln may see, from /proc. It leaves out a process that exits while list reads it. Its
// only error is one that kept it from reading /proc itself.
func list() ([]Process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}

	procs := make([]Process, 0, len(entries))
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}

		if p, err := Of(pid); err == nil {
			procs = append(procs, p)
		}
	}

	return procs, nil
}

// Of reads the process pid from /proc/<pid>/stat. Its error says that the file is missing, or that parseStat
// refuses it.
func Of(pid int) (Process, error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return Process{}, err
	}

	return parseStat(pid, stat)
}

// parseStat reads the process pid from stat, the text of its /proc/<pid>/stat. The second field, the program's
// name, may hold spaces and parentheses. So parseStat reads the fields after the last closing
// parenthesis. It fails for a line with none, or too few fields after it, or a field that is no number.
func parseStat(pid int, stat []byte) (Process, error) {
	end := bytes.LastIndexByte(stat, ')')
	// After the name come the state, the parent, the group, and at the 20th place, the start.
	fields := strings.Fields(string(stat[end+1:]))
	if end < 0 || len(fields) < 20 {
		return Process{}, fmt.Errorf("the stat of process %d is cut short: %q", pid, stat)
	}

	parent, errParent := strconv.Atoi(fields[1])
	group, errGroup := strconv.Atoi(fields[2])
	born, errBorn := strconv.ParseInt(fields[19], 10, 64)
	if err := errors.Join(errParent, errGroup, errBorn); err != nil {
		return Process{}, fmt.Errorf("the stat of process %d: %w", pid, err)
	}

	// X is the state of a dead process, which has exited too.
	zombie := fields[0] == "Z" || fields[0] == "X"
	return Process{PID: pid, Parent: parent, Group: group, Born: born, Zombie: zombie}, nil
}
