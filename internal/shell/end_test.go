package shell

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestEndLeftoversSparesAnother checks that a program lives on which only has the number of a command by now that a
// killed kiln ran.
func TestEndLeftoversSparesAnother(t *testing.T) {
	t.Parallel()

	another := exec.CommandContext(t.Context(), "sleep", "60")
	if err := another.Start(); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()

	left := strconv.Itoa(another.Process.Pid) + " Mon Jan  2 15:04:05 2006\n"
	if err := os.WriteFile(dir+".runs", []byte(left), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := EndLeftovers(t.Context(), dir); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(dir + ".runs"); err == nil {
		t.Error("the note of the command is still there")
	}

	_ = another.Process.Signal(unix.SIGTERM)
	_ = another.Wait()

	if by := another.ProcessState.Sys().(syscall.WaitStatus).Signal(); by != unix.SIGTERM {
		t.Errorf("the other program ended by %v, and not by this test", by)
	}
}

// TestRunCutOffEndsAll checks that a command which is cut off, as at a time limit, leaves nothing running, also no
// program in a group of its own.
func TestRunCutOffEndsAll(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	server := 0

	go func() {
		defer cancel()

		for end := time.Now().Add(10 * time.Second); server == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			text, _ := os.ReadFile(filepath.Join(dir, "server"))
			server, _ = strconv.Atoi(strings.TrimSpace(string(text)))
		}
	}()

	err := Run(ctx, dir, "set -m; sleep 60 & echo $! >new; mv new server; sleep 60", io.Discard, io.Discard)
	if !errors.Is(err, context.Canceled) || server == 0 {
		t.Fatalf("the command gives %v, and started the program %d", err, server)
	}

	for end := time.Now().Add(5 * time.Second); unix.Kill(server, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			_ = unix.Kill(server, unix.SIGKILL)

			t.Fatal("what the command started still runs")
		}
	}
}
