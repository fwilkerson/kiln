// Package shell runs the commands that a project gives kiln, such as those of its gate or a monitor's check, and ends
// all that is left of one that kiln cuts off.
//
// All that a command started ends with it, also where the program that started it is gone, in two cases:
//
//   - The context of [Run] ends, as at a time limit. Run then ends all of it before it returns, or says what is
//     left.
//   - kiln itself is killed. The command runs on until the next kiln calls [Clean] for the same checkout, as it does
//     before it works there again.
//
// The session of processes that the command leads tells what it started, and so does a mark in the environment, for a
// program that began a session of its own. One is missed there only where it did that, the program that started it is
// gone, and the mark cannot be read: it got a new environment, or came with macOS, which hides those.
//
// Where a command ends by itself while its kiln runs, whether it did well or failed, kiln ends nothing more. A dev
// server that it left in the background runs on, and no later kiln ends that either. So a gate has to stop what it
// starts.
package shell

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/fwilkerson/kiln/internal/git"
)

// Clean gets a checkout ready for commands to run in. It ends all that a killed kiln left running there, then checks
// out the commit and drops every other change, except for files that git ignores. It makes the checkout if there is
// none. Nobody else may be at work in it.
func Clean(ctx context.Context, tree git.Worktree, commit string) error {
	if err := endLeftovers(tree.Dir); err != nil {
		return err
	}

	return tree.Reset(ctx, commit)
}

// Run runs a shell command in dir as it is written, and adds env to its environment. The command is for sh, and runs
// with bash, whose pipefail has a pipe fail with any of its commands. out and failed get what it printed once it ended,
// and may be the same. The command does not learn which job it runs for, since a kiln that it starts, as in a test,
// would act on that job.
//
// Only one command at a time may run in dir. A file beside dir says which one does.
func Run(ctx context.Context, dir, command string, out, failed io.Writer, env ...string) error {
	// The shell itself notes who it is, before it becomes the command. So the note is there though kiln is killed.
	const noted = `{ echo $(LC_ALL=C TZ=UTC /bin/ps -o pid=,lstart= -p $$) "$2" >"$1"; } 2>/dev/null; ` +
		`exec /bin/bash --posix -o pipefail -c "$3"`

	// A command that this one runs through another kiln has a mark of its own beside this one, since the names differ.
	mark := "STARTED_BY_KILN_" + rand.Text()

	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", noted, "bash", dir+noteSuffix, mark, command)

	var left error // why something of it may still run after a cut-off. The next Clean then tries again

	defer func() {
		if left == nil {
			_ = os.Remove(dir + noteSuffix)
		}
	}()

	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(git.OutsideHook(os.Environ()), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "KILN" || strings.HasPrefix(name, "KILN_")
	})

	cmd.Env = append(append(cmd.Env, env...), mark+"=1")
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { left = endAll(cmd.Process.Pid, mark); return left }
	// It prints into files. A pipe would break once kiln is killed, and could end the command, but not all it started.
	printed := func(to io.Writer) (f *os.File, done func() error, err error) {
		if f, err = os.CreateTemp("", "kiln-"); err != nil {
			return nil, nil, err
		}

		return f, func() error {
			_, err := f.Seek(0, io.SeekStart)
			if err == nil {
				_, err = io.Copy(to, f)
			}

			return errors.Join(err, f.Close())
		}, os.Remove(f.Name())
	}

	stdout, copyOut, err := printed(out)
	if err != nil {
		return err
	}

	stderr, copyFailed := stdout, func() error { return nil }
	if failed != out {
		if stderr, copyFailed, err = printed(failed); err != nil {
			return errors.Join(err, stdout.Close())
		}
	}

	cmd.Stdout, cmd.Stderr = stdout, stderr

	err = cmd.Run()
	if err := errors.Join(copyOut(), copyFailed()); err != nil {
		return err
	}

	exit := new(exec.ExitError)
	switch {
	case left != nil:
		return fmt.Errorf("%w, and %w", ctx.Err(), left)
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &exit) && exit.ExitCode() == 128+int(unix.SIGPIPE):
		return fmt.Errorf("%w: a command in a pipe was cut off, since the next one had read enough. "+
			"If that is no failure, have the next one read all, as sed -n 1p does for head -1, "+
			"and grep for grep -q", err)
	}

	return err
}
