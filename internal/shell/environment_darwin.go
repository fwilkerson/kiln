package shell

import "golang.org/x/sys/unix"

// environment is what a program was started with: its arguments and its variables. macOS leaves out the variables of a
// program that came with it, and all of what another user runs.
func environment(id int) []byte {
	text, _ := unix.SysctlRaw("kern.procargs2", id)
	return text
}
