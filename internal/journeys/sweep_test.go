package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// TestMain lets the test's own program be the one that cleans up, as [startCleaner] starts it. After a job
// ends, kiln starts itself to look for more work, which is this program too, and does nothing here.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == sweepArg {
		sweep(os.Args[2])
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "tick" {
		return
	}

	os.Exit(withRex(m))
}

// TestNothingIsLeftRunning checks that a program which left its parent's group ends with the folder it works in, and
// that one beside the folder goes on.
func TestNothingIsLeftRunning(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("lsof"); err != nil {
		t.Skip("lsof is not here, and the journeys do not start without it")
	}

	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(top, "journeys")
	runs := map[string]*exec.Cmd{}

	for _, name := range []string{"journeys/shop", "journeys-of-another"} {
		place := filepath.Join(top, name)
		if err := os.MkdirAll(place, 0o755); err != nil {
			t.Fatal(err)
		}

		cmd := exec.CommandContext(t.Context(), "cat")
		cmd.Dir, cmd.SysProcAttr = place, &syscall.SysProcAttr{Setsid: true}
		if _, err := cmd.StdinPipe(); err != nil { // which stays open, so it runs until it is ended
			t.Fatal(err)
		}

		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		runs[name] = cmd
	}

	clean, err := startCleaner(dir)
	if err != nil {
		t.Fatal(err)
	}

	if err := clean(); err != nil {
		t.Fatal(err)
	}

	// Each that the cleaner left alone ends by this signal.
	by := map[string]syscall.Signal{}

	for name, cmd := range runs {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		by[name] = cmd.ProcessState.Sys().(syscall.WaitStatus).Signal()
	}

	if by["journeys/shop"] != syscall.SIGKILL {
		t.Error("a program in the folder still runs")
	}

	if by["journeys-of-another"] != syscall.SIGTERM {
		t.Error("a program beside the folder was ended")
	}

	if _, err := os.Stat(dir); err == nil {
		t.Error("the folder is still there")
	}
}
