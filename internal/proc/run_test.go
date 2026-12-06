package proc_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/proc"
)

// TestRunKeepsQuietChild holds that Run kills a successful command's group only when a child held its output. A
// helper that closed its output, such as a build daemon, keeps running for the next command. The helper shows it
// lives by answering a signal, so no pause decides whether it was killed.
func TestRunKeepsQuietChild(t *testing.T) {
	dir := t.TempDir()
	helper := `trap "touch alive; exit" USR1; touch ready; while :; do sleep 1; done`
	start := "sh -c '" + helper + "' >/dev/null 2>&1 & echo $! >pid"
	if err := proc.Run(t.Context(), proc.Command{Path: "/bin/sh", Args: []string{"-c", start}, Dir: dir}); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "pid"))
	var pid int
	if _, scanErr := fmt.Sscan(string(raw), &pid); err != nil || scanErr != nil {
		t.Fatalf("the child's pid: %v, %v", err, scanErr)
	}

	defer syscall.Kill(pid, syscall.SIGKILL)
	for _, step := range []string{"ready", "alive"} {
		if !answers(pid, filepath.Join(dir, step)) {
			t.Fatalf("the quiet child, process %d, was killed before it was %s", pid, step)
		}

		_ = syscall.Kill(pid, syscall.SIGUSR1)
	}
}

// answers waits until the process pid writes file, and reports whether it did before it exited.
func answers(pid int, file string) bool {
	for {
		if _, err := os.Stat(file); err == nil {
			return true
		}

		if p, err := proc.Of(pid); err != nil || p.Zombie {
			return false
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// TestRunSessionEndsServer holds that no server a session started outlives RunSession. A session starts one as kiln's
// contract says: in the background, disowned, so the shell exits and leaves it. Its working directory may lie inside
// Command.Dir or outside it. The server's port refuses a connection once RunSession returns, whether the shell exited
// or the ctx ended.
func TestRunSessionEndsServer(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		for _, where := range []string{"inside", "outside"} {
			for _, end := range []string{"the shell exits", "the ctx ends"} {
				t.Run(fmt.Sprintf("%s, %s Dir, %s", filepath.Base(shell), where, end), func(t *testing.T) {
					t.Parallel()
					serverEnds(t, shell, where == "inside", end == "the ctx ends")
				})
			}
		}
	}
}

// serverEnds fails t when a server that shell starts still answers once RunSession returns. The shell starts the server
// on a free port, and waits until it answers. The server's working directory lies under Command.Dir when inside, and
// elsewhere otherwise. When cancel, the shell then waits, and serverEnds ends the ctx that RunSession runs with.
func serverEnds(t *testing.T, shell string, inside, cancel bool) {
	dir, cwd := t.TempDir(), t.TempDir()
	if inside {
		cwd = filepath.Join(dir, "app")
		if err := os.Mkdir(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	port := freePort(t)
	ready := filepath.Join(dir, "ready")
	script := fmt.Sprintf(`cd %q && nc -lk 127.0.0.1 %d >/dev/null 2>&1 & disown
until nc -z 127.0.0.1 %d; do sleep 0.05; done; touch %q`, cwd, port, port, ready)
	if cancel {
		script += "; sleep 60"
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- proc.RunSession(ctx, proc.Command{Path: shell, Args: []string{"-c", script}, Dir: dir})
	}()

	if cancel {
		for _, err := os.Stat(ready); err != nil; _, err = os.Stat(ready) {
			time.Sleep(10 * time.Millisecond)
		}

		stop()
	}

	err := <-done
	if _, statErr := os.Stat(ready); statErr != nil {
		t.Fatalf("the server never answered: %v", err)
	}

	if answered(port) {
		t.Fatalf("the server on port %d outlived RunSession", port)
	}
}

// freePort answers a port that no listener holds, as the system picks one for port 0.
func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// answered is whether port still takes connections after a second. A killed process may hold its port for a moment.
func answered(port int) bool {
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			return false
		}

		c.Close()
	}

	return true
}

// TestRunRelayedPassesOnTheEnd holds that RunRelayed sends its program SIGINT once ctx ends, and waits for the
// program to end. The program writes a file as it ends, so no pause decides the test.
func TestRunRelayedPassesOnTheEnd(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	script := `trap "touch interrupted; exit 3" INT; touch ready; while :; do sleep 0.1; done`
	done := make(chan error, 1)
	go func() {
		done <- proc.RunRelayed(ctx, proc.Command{Path: "/bin/sh", Args: []string{"-c", script}, Dir: dir})
	}()

	for _, err := os.Stat(filepath.Join(dir, "ready")); err != nil; _, err = os.Stat(filepath.Join(dir, "ready")) {
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	err := <-done
	if exit, ok := errors.AsType[*proc.Exited](err); !ok || exit.Code != 3 {
		t.Errorf("RunRelayed answered %v, want the exit of the program's trap, 3", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "interrupted")); err != nil {
		t.Errorf("the program got no SIGINT: %v", err)
	}
}
