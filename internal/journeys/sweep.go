package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// sweepArg is the first argument of the process that cleans up.
const sweepArg = "sweep"

// processesIn finds the processes that work in dir or were started with a path in it, and all that those started. A
// session and the kiln that outlives a tab work there, whatever their parent is by now. Claude Code starts git in the
// home folder.
func processesIn(dir string) ([]int, error) {
	// lsof exits with 1 where a process ended while it looked.
	out, err := exec.Command("lsof", "-w", "-a", "-d", "cwd", "-u", strconv.Itoa(os.Getuid()), "-F", "pn").Output()
	if len(out) == 0 {
		return nil, fmt.Errorf("lsof: %w", err)
	}

	var (
		found []int
		pid   int
	)

	for line := range strings.Lines(string(out)) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case line == "n"+dir || strings.HasPrefix(line, "n"+dir+"/"):
			found = append(found, pid)
		}
	}

	out, err = exec.Command("ps", "-A", "-ww", "-o", "pid=,ppid=,command=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}

	children := map[int][]int{}

	for line := range bytes.Lines(out) {
		var pid, parent int
		if _, err := fmt.Sscan(string(line), &pid, &parent); err != nil {
			continue
		}

		children[parent] = append(children[parent], pid)
		if bytes.Contains(line, []byte(dir+"/")) {
			found = append(found, pid)
		}
	}

	all := map[int]bool{os.Getpid(): true}

	for len(found) > 0 {
		pid := found[0]
		found = found[1:]

		if !all[pid] {
			all[pid] = true
			found = append(found, children[pid]...)
		}
	}

	delete(all, os.Getpid())

	return slices.Collect(maps.Keys(all)), nil
}

// startCleaner starts a process that ends all that runs in dir, and deletes dir, once clean is called or this process
// is gone. So nothing is left either where this one is killed, as kiln kills a check.
func startCleaner(dir string) (clean func() error, err error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(self, sweepArg, dir)
	cmd.Dir = "/"
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // what ends this one's group leaves it alone

	alive, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	return func() error { return errors.Join(alive.Close(), cmd.Wait()) }, nil
}

// sweep waits until its standard input closes, which it does once the journeys end or are killed. Then it kills all
// that runs in dir, and deletes dir.
func sweep(dir string) {
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	_, _ = io.Copy(io.Discard, os.Stdin) // until the other end closes

	// One that is about to start another may do so between the look and its end, so one empty look is not enough.
	for looks, empty := 1, 0; empty < 3; looks++ {
		left, err := processesIn(dir)
		if empty++; err != nil || len(left) > 0 {
			empty = 0
		}

		for _, pid := range left {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}

		// It counts looks and not the time, since one look may take seconds on a busy machine.
		if time.Sleep(50 * time.Millisecond); empty == 0 && looks >= 100 {
			fmt.Fprintf(os.Stderr, "journeys: the processes %v may still run in %s (%v)\n", left, dir, err)
			os.Exit(1)
		}
	}

	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, "journeys:", err)
		os.Exit(1)
	}
}
