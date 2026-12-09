package scenariotest

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// subreaperMain runs subreaper, the program a script runs a command under on Linux:
//
//	subreaper <program> [args...]
//
// It makes itself a subreaper, and runs the program with its own input, output and variables. An orphan of the
// program then becomes the child of subreaper, and lives on, as under systemd. subreaper exits as the program did:
// with its status, or with 128 plus the number of its signal. It exits 2 for a usage error, or a program that never
// started.
func subreaperMain() int {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: subreaper <program> [args...]")
		return 2
	}

	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		fmt.Fprintln(os.Stderr, "subreaper:", err)
		return 2
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		fmt.Fprintln(os.Stderr, "subreaper:", err)
		return 2
	}

	if status := cmd.ProcessState.Sys().(syscall.WaitStatus); status.Signaled() {
		return signaledBase + int(status.Signal())
	}

	return cmd.ProcessState.ExitCode()
}
