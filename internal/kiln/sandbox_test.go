package kiln

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/gittest"
)

// TestWritableInSessionShell holds that a command of writablePathCommands prints what it prints in a session's shell.
// kiln starts the shell that SHELL names. It starts /bin/zsh with no SHELL, or for a shell no session runs, such as
// tcsh. That shell runs the command with sh -c. So the shell reads its startup files, such as ~/.zshenv, and the
// command keeps sh's syntax. The test gives kiln no variable that ~/.zshenv exports, such as GOPATH, as a terminal
// that never sourced it would. A gate's command and a monitor's script still run with sh alone.
func TestWritableInSessionShell(t *testing.T) {
	t.Parallel()
	// The stand-in is named bash: Claude Code runs a session's commands only in zsh or bash.
	fake := filepath.Join(t.TempDir(), "bash")
	script := "#!/bin/sh\nexport CACHE=/tmp/from-fake\nexec /bin/sh \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		shell, command string
		want           []string
	}{
		"zsh reads ~/.zshenv":           {shell: "/bin/zsh", command: `echo "$CACHE"`, want: []string{"/tmp/from-zshenv"}},
		"no SHELL starts /bin/zsh":      {command: `echo "$CACHE"`, want: []string{"/tmp/from-zshenv"}},
		"SHELL names the shell started": {shell: fake, command: `echo "$CACHE"`, want: []string{"/tmp/from-fake"}},
		"a shell no session runs":       {shell: "/bin/tcsh", command: `echo "$CACHE"`, want: []string{"/tmp/from-zshenv"}},
		"the command is still sh's": {shell: "/bin/zsh", command: `x="a b"; for p in $x; do echo /tmp/$p; done`,
			want: []string{"/tmp/a", "/tmp/b"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := sessionShellEnv(t, tc.shell)
			h := gittest.New(t)
			h.CommitFiles(mainBranch, gittest.Files{configFile: `{"gate": ["true"], "rounds": 1, "writablePathCommands": [` +
				jsonString(tc.command) + `]}`})
			l, err := (&Repo{top: t.TempDir(), git: h, env: env}).reached(t.Context(), claude.Launch{})
			if err != nil || !slices.Equal(l.Writable, tc.want) {
				t.Errorf("the launch holds the writable paths %q, %v; want %q", l.Writable, err, tc.want)
			}
		})
	}

	t.Run("a gate's command and a monitor's script", func(t *testing.T) {
		t.Parallel()
		runners := commandRunners(t, config{}.shell(sessionShellEnv(t, "/bin/zsh")))
		for _, runner := range []string{"a gate's command", "a monitor's check, command or gauge"} {
			out, err := runners[runner](git.Worktree(t.TempDir()), `echo "CACHE=$CACHE"`)
			if err != nil || out != "CACHE=\n" {
				t.Errorf("%s printed %q, %v; want CACHE empty, as sh alone gives it", runner, out, err)
			}
		}
	})
}

// sessionShellEnv is an environment of kiln's that lacks what ~/.zshenv exports: PATH, TMPDIR, and a home whose
// .zshenv exports CACHE. It holds SHELL only when shell is not empty, and never CACHE.
func sessionShellEnv(t *testing.T, shell string) []string {
	home := t.TempDir()
	zshenv := []byte("export CACHE=/tmp/from-zshenv\n")
	if err := os.WriteFile(filepath.Join(home, ".zshenv"), zshenv, 0o644); err != nil {
		t.Fatal(err)
	}

	env := []string{"PATH=/usr/bin:/bin", "TMPDIR=" + os.TempDir(), "HOME=" + home}
	if shell != "" {
		env = append(env, "SHELL="+shell)
	}

	return env
}

// jsonString is s as a JSON string.
func jsonString(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

// TestContractStopsServer holds that the contract stops a server as Claude Code's sandbox lets it. The sandbox lets a
// command signal only the processes that the same command started. The contract shows its commands as indented lines.
// The first starts a server, and the last stops it. The stop holds no kill, and no code span shows one. Each command
// runs in a shell of its own, as contractServerStops says.
func TestContractStopsServer(t *testing.T) {
	t.Parallel()
	facts := []string{"`pkill`, `pgrep` and `ps` fail", "kiln kills each process you started when your turn ends"}
	for _, fact := range facts {
		if !strings.Contains(sandboxContract, fact) {
			t.Errorf("the contract no longer says %q", fact)
		}
	}

	if span := regexp.MustCompile("`kill[ `][^`]*`").FindString(sandboxContract); span != "" {
		t.Errorf("the contract shows %s, which the sandbox refuses in a command that did not start the server", span)
	}

	commands := contractCommands()
	if len(commands) < 2 {
		t.Fatalf("the contract shows %d indented command; want the start of a server, then a later command that "+
			"stops it with no kill:\n%q", len(commands), commands)
	}

	start, stop := commands[0], commands[len(commands)-1]
	if strings.Contains(stop, "kill") {
		t.Errorf("the contract stops a server with %q; the sandbox refuses a kill in a command that did not start it",
			stop)
	}

	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			contractServerStops(t, shell, start, stop)
		})
	}
}

// contractCommands answers the contract's indented lines, a command each, in the order the contract shows them.
func contractCommands() []string {
	var commands []string
	for line := range strings.Lines(sandboxContract) {
		if command, ok := strings.CutPrefix(line, "    "); ok {
			commands = append(commands, strings.TrimSpace(command))
		}
	}

	return commands
}

// contractServers are the servers a contract's start must stop, by name. Each records the process ID of the program
// that holds the port. A wrapper forks its server and ends on SIGTERM, as go run and npm run do.
var contractServers = map[string]string{
	"a server":           `sh -c 'echo $$ >>"$TMPDIR/servers"; exec nc -lk 127.0.0.1 "$KILN_PORT"'`,
	"a wrapper's server": `sh -c 'nc -lk 127.0.0.1 "$KILN_PORT" & echo $! >>"$TMPDIR/servers"; wait'`,
}

// contractServerStops fails t unless shell's commands start each of contractServers, stop it, and start it again.
// Each step is a command of its own, and each start takes the same port. A stop ends each server started before it.
// A restart may run the stop and the start in one command.
func contractServerStops(t *testing.T, shell, start, stop string) {
	for name, server := range contractServers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			port, dir := freePort(t), t.TempDir()
			env := []string{"PATH=/usr/bin:/bin", "TMPDIR=" + dir, "KILN_PORT=" + strconv.Itoa(port)}
			t.Cleanup(func() { killServers(dir) })
			start := strings.ReplaceAll(start, "<command>", server)
			for i, step := range []struct {
				command      string
				serves, ends bool
			}{{start, true, false}, {stop, false, true}, {start, true, false}, {stop + "; " + start, true, true},
				{stop, false, true}} {
				before := serverIDs(dir)
				runOwnShell(t, shell, env, step.command)
				if serves(port, step.serves) != step.serves {
					t.Fatalf("after command %d, %q, the port answers %v; want %v", i+1, step.command, !step.serves,
						step.serves)
				}

				if left := running(before); step.ends && len(left) > 0 {
					t.Fatalf("after command %d, %q, the servers %v still run", i+1, step.command, left)
				}
			}
		})
	}
}

// serverIDs answers the process IDs that contractServers recorded in dir.
func serverIDs(dir string) []int {
	raw, _ := os.ReadFile(filepath.Join(dir, "servers"))
	var ids []int
	for field := range strings.FieldsSeq(string(raw)) {
		if id, err := strconv.Atoi(field); err == nil {
			ids = append(ids, id)
		}
	}

	return ids
}

// running answers those of ids whose processes still run after up to 5 seconds.
func running(ids []int) []int {
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		left := slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return syscall.Kill(id, 0) != nil })
		if len(left) == 0 || time.Now().After(deadline) {
			return left
		}
	}
}

// killServers kills each server that contractServers recorded in dir. A start may move a server out of the shell's
// process group.
func killServers(dir string) {
	for _, id := range serverIDs(dir) {
		_ = syscall.Kill(id, syscall.SIGKILL)
	}
}

// runOwnShell runs command in a shell of its own, in a process group that the test kills once it ends.
func runOwnShell(t *testing.T, shell string, env []string, command string) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-c", command)
	cmd.Env, cmd.SysProcAttr = env, &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%s -c %q: %v", shell, command, err)
	}
}

// serves is whether port takes a connection, waiting up to 5 seconds for it to turn from !want to want.
func serves(port int, want bool) bool {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		c, err := net.DialTimeout("tcp", address, time.Second)
		if err == nil {
			_ = c.Close()
		}

		if (err == nil) == want || time.Now().After(deadline) {
			return err == nil
		}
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
