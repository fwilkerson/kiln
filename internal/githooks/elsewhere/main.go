// Command elsewhere stops a commit whose test results count in this checkout alone, since the gate would run those
// tests again each time. git runs it through lefthook before a commit, once the tests have passed.
//
// It asks for the tests in a copy of what is staged, and Go should have all of their results. A package may also run
// there because the working tree holds more than the commit. So what ran in the first copy has to come from the cache
// in a second one.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/githooks/staged"
)

func main() {
	if err := check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func check() error {
	var again []string

	for range 2 {
		var err error
		if again, err = testCopy(); err != nil || len(again) == 0 {
			return err
		}
	}

	return fmt.Errorf("The gate would run the tests of these packages each time, though they passed here:\n%s\n"+
		"A test there opens a file of this repository by its path, or changes its folder, so Go counts the result for "+
		"one checkout alone. Have it read the file from an embed.FS, as files.go does, or work in a folder of its own",
		strings.Join(again, "\n"))
}

// testCopy tests a new copy of what is staged, and returns the packages whose results Go did not have.
func testCopy() (ran []string, err error) {
	dir, err := os.MkdirTemp("", "kiln-elsewhere-")
	if err != nil {
		return nil, err
	}

	defer os.RemoveAll(dir)

	if _, err := staged.Copy(dir); err != nil {
		return nil, err
	}

	cmd := exec.Command("go", "tool", "jig", "test", "./...")
	cmd.Dir = filepath.Join(dir, "new")
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })

	said, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("The tests fail on a copy of what is staged: %w\n%s", err, said)
	}

	for line := range strings.Lines(string(said)) {
		if words := strings.Fields(line); len(words) > 1 && words[0] == "ok" && !strings.Contains(line, "(cached)") {
			ran = append(ran, words[1])
		}
	}

	return ran, nil
}
