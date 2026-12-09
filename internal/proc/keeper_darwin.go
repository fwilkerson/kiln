package proc

import "os/exec"

// keeper does nothing on macOS, where the tree adopts a session's orphans by their working directory.
type keeper struct{}

// newKeeper answers nil: no keeper runs on macOS.
func newKeeper() *keeper { return nil }

func (*keeper) prepare(*exec.Cmd) error { return nil }

func (*keeper) started() {}

func (*keeper) answer(err error) error { return err }
