package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// lockTime is how long kiln waits for another git. A commit may hold the lock while the project's hooks run.
const lockTime = time.Minute

// locked finds what git says where another git holds the lock of the index, of a branch or of the settings.
var locked = regexp.MustCompile(`(\.lock'|could not lock config file .+): File exists`)

// hookVars name the repository of a git hook to all that the hook runs.
var hookVars = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
	"GIT_PREFIX"}

// OutsideHook is an environment without what a git hook adds to it. A program that runs git would otherwise act on the
// repository of the hook, and not on the one it runs in.
func OutsideHook(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(hookVars, name)
	})
}

// Patiently does something with git, and does all of it again while another git holds a lock, such as a commit of the
// developer's. That git may move a branch or check out another, so what do relies on has to be read within it. A lock
// that is still there after a minute is the error.
func Patiently(ctx context.Context, do func() error) error {
	var held error

	for start := time.Now(); ; {
		err := do()
		if err != nil && held != nil && ctx.Err() != nil {
			return held // the end of ctx cut this try off, and the lock is why it was still at it
		}

		if err == nil || !locked.MatchString(err.Error()) || time.Since(start) > lockTime {
			return err
		}

		select {
		case <-ctx.Done():
			return err
		case <-time.After(100 * time.Millisecond):
			held = err
		}
	}
}

// PlainPaths is what to add to an environment so that git prints letters such as ü in a path as they are. env may hold
// settings for git already, and those stay.
func PlainPaths(env []string) []string {
	n := 0

	for _, v := range env {
		if count, ok := strings.CutPrefix(v, "GIT_CONFIG_COUNT="); ok {
			n, _ = strconv.Atoi(count)
		}
	}

	return []string{fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+1), fmt.Sprintf("GIT_CONFIG_KEY_%d=core.quotePath", n),
		fmt.Sprintf("GIT_CONFIG_VALUE_%d=false", n)}
}

// command is git with arguments, to run in dir. Once ctx ends, it is asked to end. A git that is killed leaves its lock
// files behind, and no other git then works there.
func command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = dir, environ()
	cmd.Cancel = func() error { return cmd.Process.Signal(unix.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second

	return cmd
}

// environ is the environment for git. A git hook that runs kiln sets GIT_DIR, which would win over the directory that
// git starts in. The board looks all the time, and must not hold the index while the developer commits. What lands is
// what a commit holds, and not what git replace shows for it.
func environ() []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	env = append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "LANGUAGE=en") // [locked] reads what git says

	return append(env, PlainPaths(env)...)
}

// git runs git in dir, and returns what it prints without the last line break. It waits while another git holds a lock.
func git(ctx context.Context, dir string, args ...string) (out string, err error) {
	err = Patiently(ctx, func() error {
		out, err = gitNow(ctx, dir, args...)
		return err
	})

	return out, err
}

// gitNow is git without the wait.
func gitNow(ctx context.Context, dir string, args ...string) (string, error) {
	return run(command(ctx, dir, args...))
}

// list runs a git command that lists files, and returns its entries. git otherwise quotes some paths. of are the files
// and folders to look at, or none for all.
func list(ctx context.Context, dir string, command []string, of ...string) ([]string, error) {
	args := slices.Concat([]string{"--literal-pathspecs", command[0], "-z"}, command[1:], []string{"--"}, of)

	out, err := git(ctx, dir, args...)
	if err != nil || out == "" {
		return nil, err
	}

	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), nil
}

// run runs a [command], and returns what it prints without the last line break.
func run(cmd *exec.Cmd) (string, error) {
	var out, failed bytes.Buffer

	cmd.Stdout, cmd.Stderr = &out, &failed
	// A git that did well may leave a hook's program running, which holds on to the output.
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", fmt.Errorf("git %s: %w: %s", cmd.Args[1], err, strings.TrimSpace(failed.String()+out.String()))
	}

	return strings.TrimSuffix(out.String(), "\n"), nil
}
