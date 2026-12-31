package fixture

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// TestAProgramRunsOnceWritten checks that a program runs as soon as it is written, while others start beside it.
func TestAProgramRunsOnceWritten(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "linux" {
		t.Skip("only Linux refuses to run a file that is open for writing")
	}

	dir := t.TempDir()

	var all sync.WaitGroup

	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		all.Go(func() {
			for range 50 {
				program := filepath.Join(dir, name)
				if err := WriteFile(program, "#!/bin/sh\n"); err != nil {
					t.Error(err)
					return
				}

				if err := exec.CommandContext(t.Context(), program).Run(); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}

	all.Wait()
}
