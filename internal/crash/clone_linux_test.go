package crash_test

import (
	"fmt"
	"os/exec"
)

// cloneTree copies the directory src to dst, which must not exist, with GNU cp. It shares each file's blocks where the
// file system lets it, and otherwise copies them. A symbolic link stays a link. The error holds what cp printed.
func cloneTree(src, dst string) error {
	if out, err := exec.Command("cp", "-a", "--reflink=auto", src, dst).CombinedOutput(); err != nil {
		return fmt.Errorf("cp: %w: %s", err, out)
	}

	return nil
}
