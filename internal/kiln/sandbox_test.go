package kiln

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/gittest"
)

// TestWritableInSessionShell holds that a command of writablePathCommands prints what it prints in a session's shell.
// kiln starts the shell that SHELL names. It starts /bin/zsh with no SHELL, or for a shell no session runs, such as
// tcsh. That shell runs the command with sh -c. So the shell reads its startup files, such as ~/.zshenv, and the
// command keeps sh's syntax. A launchd job gives kiln no variable that ~/.zshenv exports, such as GOPATH. A gate's
// command and a monitor's script still run with sh alone.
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

// sessionShellEnv is the environment a launchd job gives kiln: PATH, TMPDIR, and a home whose .zshenv exports CACHE.
// It holds SHELL only when shell is not empty, and never CACHE.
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
