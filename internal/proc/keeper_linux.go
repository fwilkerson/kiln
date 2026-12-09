package proc

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// keeperEnv marks a process as a session's keeper. The keeper unsets keeperEnv before the program starts. Otherwise,
// each kiln the session starts would become a keeper too.
const keeperEnv = "KILN_PROC_KEEPER"

// reportFD is the descriptor the keeper writes its report to: the first of exec.Cmd's ExtraFiles.
const reportFD = 3

// init turns the process into a keeper, and never returns, when keeperEnv marks it as one.
func init() {
	if _, ok := os.LookupEnv(keeperEnv); ok {
		os.Exit(keep(os.Args[1:]))
	}
}

// keeper runs a session's program under a keeper, as the package doc says. The keeper never exits on the program's
// behalf. It reports how the program ended, or why it never started, on a pipe. run answers that report.
type keeper struct {
	program       string
	report, write *os.File
}

func newKeeper() *keeper { return &keeper{} }

// prepare makes cmd start the keeper, with the program of cmd and its arguments as the keeper's own. A nil keeper,
// as Run passes, changes nothing, and its started and answer do nothing too.
func (k *keeper) prepare(cmd *exec.Cmd) error {
	if k == nil {
		return nil
	}

	var err error
	if k.report, k.write, err = os.Pipe(); err != nil {
		return err
	}

	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}

	k.program = cmd.Path
	// /proc/self/exe still names the binary that runs, after an upgrade replaced its file.
	cmd.Args = append([]string{"kiln-keeper", cmd.Path}, cmd.Args[1:]...)
	cmd.Path, cmd.Env = "/proc/self/exe", append(cmd.Env, keeperEnv+"=")
	cmd.ExtraFiles = []*os.File{k.write}
	return nil
}

// started closes the end of the pipe that the keeper writes, so the report ends once the keeper exits.
func (k *keeper) started() {
	if k != nil {
		_ = k.write.Close()
	}
}

// answer is the error a run answers for its program, given err, what exec's Wait answered for the keeper. It is an
// *[Exited] for a program that failed, and the start error for a program that never started. It is err when the
// keeper left no report, as when kiln killed it.
func (k *keeper) answer(err error) error {
	if k == nil {
		return err
	}

	defer k.report.Close()
	line, _ := bufio.NewReader(k.report).ReadString('\n')
	kind, value, _ := strings.Cut(strings.TrimSpace(line), " ")
	n, convErr := strconv.Atoi(value)
	switch {
	case convErr != nil:
		return err
	case kind == "start":
		return &fs.PathError{Op: "fork/exec", Path: k.program, Err: syscall.Errno(n)}
	}

	status := syscall.WaitStatus(n)
	if status.Signaled() {
		state := "signal: " + status.Signal().String()
		if status.CoreDump() {
			state += " (core dumped)"
		}

		return &Exited{Code: -1, State: state}
	}

	if status.ExitStatus() != 0 {
		return &Exited{Code: status.ExitStatus(), State: fmt.Sprintf("exit status %d", status.ExitStatus())}
	}

	return err
}

// keep is the main of the keeper: argv is the program and its arguments. The program inherits the standard
// streams. keep writes to reportFD how the program ended, as "exit <wait status>", or "start <errno>". keep returns 0
// once it reported, and 1 when it could not.
func keep(argv []string) int {
	_ = os.Unsetenv(keeperEnv)
	syscall.CloseOnExec(reportFD)
	report := os.NewFile(reportFD, "report")
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		fmt.Fprintln(os.Stderr, "kiln: the keeper of a session cannot adopt its orphans:", err)
		return 1
	}

	attr := &syscall.ProcAttr{Env: os.Environ(), Files: []uintptr{0, 1, 2}}
	program, err := syscall.ForkExec(argv[0], argv, attr)
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		_, err = fmt.Fprintf(report, "start %d\n", int(errno))
	} else if err == nil {
		_, err = fmt.Fprintf(report, "exit %d\n", int(reap(program)))
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "kiln: the keeper of a session:", err)
		return 1
	}

	return 0
}

// reap waits on each child of the keeper until none remains, and answers how program ended. Once program has exited,
// reap kills the children that remain after each wait. An orphan of a killed child becomes the keeper's, so a later
// pass kills it too.
func reap(program int) syscall.WaitStatus {
	var status syscall.WaitStatus
	done := false
	for {
		var ws syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &ws, 0, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case err != nil:
			return status
		case pid == program:
			status, done = ws, true
		}

		if done {
			killChildren()
		}
	}
}

// killChildren kills each living child of the keeper.
func killChildren() {
	procs, _ := list()
	me := os.Getpid()
	for _, p := range procs {
		if p.Parent == me && !p.Zombie {
			_ = syscall.Kill(p.PID, syscall.SIGKILL)
		}
	}
}
