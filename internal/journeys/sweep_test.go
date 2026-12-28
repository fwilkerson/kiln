package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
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
	ends := map[string]chan struct{}{}

	for _, name := range []string{"journeys/shop", "journeys-of-another"} {
		place := filepath.Join(top, name)
		if err := os.MkdirAll(place, 0o755); err != nil {
			t.Fatal(err)
		}

		cmd := exec.CommandContext(t.Context(), "sleep", "60")
		cmd.Dir, cmd.SysProcAttr = place, &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		ended := make(chan struct{})

		go func() {
			_ = cmd.Wait() // it was killed, or ends with the test

			close(ended)
		}()

		ends[name] = ended
	}

	clean, err := startCleaner(dir)
	if err != nil {
		t.Fatal(err)
	}

	if err := clean(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-ends["journeys/shop"]:
	case <-time.After(5 * time.Second):
		t.Error("a program in the folder still runs")
	}

	select {
	case <-ends["journeys-of-another"]:
		t.Error("a program beside the folder was ended")
	default:
	}

	if _, err := os.Stat(dir); err == nil {
		t.Error("the folder is still there")
	}
}
