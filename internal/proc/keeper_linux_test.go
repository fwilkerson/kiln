package proc

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestKeeperEndsOrphan holds that no orphan of a session outlives RunSession. The orphan leaves the group of its
// shell, which exits at once, so only the keeper leads to it.
func TestKeeperEndsOrphan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := `setsid sh -c 'echo $$ >pid.new && mv pid.new pid; exec sleep 600' >/dev/null 2>&1 &
until [ -e pid ]; do sleep 0.01; done`
	if err := RunSession(t.Context(), Command{Path: "/bin/sh", Args: []string{"-c", script}, Dir: dir}); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "pid"))
	pid, atoiErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err := errors.Join(err, atoiErr); err != nil {
		t.Fatal(err)
	}

	if p, err := Of(pid); err == nil && !p.Zombie {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("the orphan, process %d, outlived RunSession", pid)
	}
}

// TestKeeperExitsAsItsProgram holds that a session's program ends as it would without the keeper. The program never
// sees the variable that marks the keeper. The keeper writes nothing of its own to the standard error.
func TestKeeperExitsAsItsProgram(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ script, state string }{
		{"env; exit 3", "exit status 3"},
		{"env; kill -TERM $$", "signal: terminated"},
		{"env; kill -ABRT $$", "signal: aborted"},
		{"env; kill -SEGV $$", "signal: segmentation fault"},
		{"env; kill -PIPE $$", "signal: broken pipe"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			t.Parallel()
			var out, stderr bytes.Buffer
			c := Command{Path: "/bin/sh", Args: []string{"-c", tc.script}, Stdout: &out, Stderr: &stderr}
			err := RunSession(t.Context(), c)
			// A program that a signal ends may dump its core, which the state then names.
			if exit, ok := errors.AsType[*Exited](err); !ok || !strings.HasPrefix(exit.State, tc.state) {
				t.Errorf("RunSession answered %v, want %s", err, tc.state)
			}

			if stderr.Len() > 0 {
				t.Errorf("the standard error holds:\n%s", stderr.String())
			}

			if strings.Contains(out.String(), keeperEnv) {
				t.Errorf("the program's environment holds %s:\n%s", keeperEnv, out.String())
			}

			if !strings.Contains(out.String(), "PATH=") {
				t.Errorf("the program printed no environment:\n%s", out.String())
			}
		})
	}
}

// TestKeeperAnswersStartError holds that RunSession answers the start error of a program that execve refuses, as Run
// does, and no *Exited.
func TestKeeperAnswersStartError(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(program, []byte("\x7fELF garbage"), 0o755); err != nil {
		t.Fatal(err)
	}

	err := RunSession(t.Context(), Command{Path: program})
	if !errors.Is(err, syscall.ENOEXEC) {
		t.Errorf("RunSession answered %v, want the start error, %v", err, syscall.ENOEXEC)
	}

	if want := Run(t.Context(), Command{Path: program}); fmt.Sprint(err) != fmt.Sprint(want) {
		t.Errorf("RunSession answered %v, where Run answered %v", err, want)
	}
}
