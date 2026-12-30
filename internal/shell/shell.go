// Package shell runs the commands that a project gives kiln, such as those of its gate or a monitor's check, and ends
// all that they leave running.
//
// All that a command started ends with it, also where the program that started it is gone:
//
//   - The command ends by itself, whether it did well or failed. [Run] then ends what is left, such as a dev server in
//     the background. That changes neither what the command printed nor how it ended. What kiln has no right to end,
//     such as a program of root, runs on, and nobody is told.
//   - The context of Run ends, as at a time limit. Run then ends all of it, or says what is left.
//   - kiln itself is killed. The command runs on until the next kiln calls [Clean] for the same checkout, as it does
//     before it works there again.
//
// The session of processes that the command leads tells what it started, and so does a [Mark] in the environment, for a
// program that began a session of its own. One is missed there only where it did that, the program that started it is
// gone, and the mark cannot be read: it got a new environment, or came with macOS, which hides those.
package shell

import (
	"context"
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
	if err := ctx.Err(); err != nil {
		return err
	}

	// The shell itself notes who it is, before it becomes the command. So the note is there though kiln is killed.
	const noted = `{ echo $(LC_ALL=C TZ=UTC /bin/ps -o pid=,lstart= -p $$) "$2" >"$1"; } 2>/dev/null; ` +
		`exec /bin/bash --posix -o pipefail -c "$3"`

	// A command that this one runs through another kiln has a mark of its own beside this one, since the names differ.
	mark := NewMark()

	cmd := exec.Command("/bin/bash", "-c", noted, "bash", dir+noteSuffix, string(mark), command)

	var (
		cut  error // why kiln ends the command, or nil where that ends by itself
		left error // why something that the command started may still run, if anything does
	)

	// The next Clean fails for as long as it cannot end what a note tells of. A command that ended by itself has to
	// stop no later work, so its note goes even if something is left.
	defer func() {
		if cut == nil || left == nil {
			_ = os.Remove(dir + noteSuffix)
		}
	}()

	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(git.OutsideHook(os.Environ()), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "KILN" || strings.HasPrefix(name, "KILN_")
	})

	cmd.Env = append(append(cmd.Env, env...), string(mark))
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true}
	// It prints into files. A pipe would break once kiln is killed, and could end the command, but not all it started.
	printed := func(to io.Writer) (f *os.File, done func() error, err error) {
		if f, err = os.CreateTemp("", "kiln-"); err != nil {
			return nil, nil, err
		}

		return f, func() error {
			defer f.Close()

			// What the command left running may still print, and shares the offset of f. After a Seek it would
			// write over what is there, so this reads without one.
			info, err := f.Stat()
			if err == nil {
				_, err = io.Copy(to, io.NewSectionReader(f, 0, info.Size()))
			}

			return err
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

	if err := cmd.Start(); err != nil {
		return errors.Join(err, copyOut(), copyFailed())
	}

	ended := make(chan error, 1)

	go func() { ended <- awaitEnd(cmd.Process.Pid) }()

	select {
	case <-ctx.Done():
		cut = ctx.Err()
	case cut = <-ended:
	}

	var unread error
	if cut == nil { // what it left running may print more as it ends
		unread = errors.Join(copyOut(), copyFailed())
	}

	// The command keeps its number until Wait, so that no other program has it here.
	left = endAll(cmd.Process.Pid, mark)
	err = cmd.Wait()

	if cut != nil {
		unread = errors.Join(copyOut(), copyFailed())
	}

	if unread != nil {
		return unread
	}

	exit := new(exec.ExitError)
	switch {
	case cut != nil && left != nil:
		return fmt.Errorf("%w, and %w", cut, left)
	case cut != nil:
		return cut
	case errors.As(err, &exit) && exit.ExitCode() == 128+int(unix.SIGPIPE):
		return fmt.Errorf("%w: a command in a pipe was cut off, since the next one had read enough. "+
			"If that is no failure, have the next one read all, as sed -n 1p does for head -1, "+
			"and grep for grep -q", err)
	}

	return err
}
