package shell

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	another.SysProcAttr = &unix.SysProcAttr{Setsid: true}
	if err := another.Start(); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()

	left := strconv.Itoa(another.Process.Pid) + " Mon Jan  2 15:04:05 2006 STARTED_BY_KILN_ANOTHER\n"
	if err := os.WriteFile(dir+".runs", []byte(left), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := EndLeftovers(dir); err != nil {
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

// TestEndLeftoversSparesItself checks that a kiln goes on which cleans up after a command that had started it.
func TestEndLeftoversSparesItself(t *testing.T) {
	t.Parallel()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(dir+".runs", []byte("99999999 Mon Jan  2 15:04:05 2006 STARTED_BY_KILN_IT\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	kiln := exec.CommandContext(ctx, self, "clean", dir)

	kiln.Env = append(os.Environ(), "STARTED_BY_KILN_IT=1")
	if err := kiln.Run(); err != nil {
		t.Errorf("the kiln ends with %v", err)
	}
}

// TestMain lets the test's own program be a kiln that runs a command, and what that command starts.
func TestMain(m *testing.M) {
	switch args := os.Args[1:]; args[0] {
	case "run":
		_ = Run(context.Background(), args[1], args[2], io.Discard, io.Discard)
	case "clean":
		if err := EndLeftovers(args[1]); err != nil {
			panic(err)
		}
	case "detach": // as node does with a child that is to outlive it
		server := exec.Command(os.Args[0], "serve")
		server.SysProcAttr = &unix.SysProcAttr{Setsid: true}

		if err := server.Start(); err != nil {
			panic(err)
		}

		if err := os.WriteFile("session", []byte(strconv.Itoa(server.Process.Pid)), 0o600); err != nil {
			panic(err)
		}
	case "serve":
		time.Sleep(time.Minute)
	default:
		os.Exit(m.Run())
	}
}

// TestNothingOutlivesACommand checks that nothing a command started runs on once it is cut off, as at a time limit, or
// once the next kiln cleaned up after one that was killed. The programs that started the servers are gone by then.
func TestNothingOutlivesACommand(t *testing.T) {
	t.Parallel()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// The server in the group does not end when asked.
	command := "trap 'echo >asked; exit' TERM; " +
		"bash -c 'trap \"\" TERM; set -m; sleep 60 & echo $! >group.new; mv group.new group'; " +
		"'" + self + "' detach; sleep 60 & wait"

	for name, cutOff := range map[string]func(t *testing.T, dir string, started func()){
		"at a time limit": func(t *testing.T, dir string, started func()) {
			t.Helper()

			ctx, cancel := context.WithCancel(t.Context())
			go func() { defer cancel(); started() }()

			if err := Run(ctx, dir, command, io.Discard, io.Discard); !errors.Is(err, context.Canceled) {
				t.Errorf("the command gives %v", err)
			}
		},
		"as kiln is killed": func(t *testing.T, dir string, started func()) {
			t.Helper()

			kiln := exec.CommandContext(t.Context(), self, "run", dir, command)
			if err := kiln.Start(); err != nil {
				t.Fatal(err)
			}

			started()

			_ = kiln.Process.Kill()
			_ = kiln.Wait()

			if err := EndLeftovers(dir); err != nil {
				t.Error(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			servers := map[string]int{"group": 0, "session": 0}

			cutOff(t, dir, func() {
				for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
					missing := false

					for in := range servers {
						text, _ := os.ReadFile(filepath.Join(dir, in))
						servers[in], _ = strconv.Atoi(string(bytes.TrimSpace(text)))
						missing = missing || servers[in] == 0
					}

					if !missing {
						return
					}
				}
			})

			if _, err := os.Stat(filepath.Join(dir, "asked")); err != nil {
				t.Error("the command was not asked to end, so it could not clean up")
			}

			for in, server := range servers {
				if server == 0 {
					t.Errorf("the server in a %s of its own did not start", in)
					continue
				}

				// One that ended has its number until the system has taken note.
				for end := time.Now().Add(2 * time.Second); unix.Kill(server, 0) == nil; time.Sleep(10 * time.Millisecond) {
					if time.Now().After(end) {
						_ = unix.Kill(server, unix.SIGKILL)

						t.Errorf("the server in a %s of its own still runs", in)

						break
					}
				}
			}
		})
	}
}
