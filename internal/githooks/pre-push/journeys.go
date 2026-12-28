// Command journeys runs the journeys with the kiln of each release tag that a push brings, and fails where they do.
// git runs it through lefthook before a push, and gives it a line for each ref: the name and the commit here, then both
// there.
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	refs := bufio.NewScanner(os.Stdin)
	for refs.Scan() {
		ref := strings.Fields(refs.Text())
		if len(ref) < 4 {
			return fmt.Errorf("git gives %q for a ref, want two names and two commits", refs.Text())
		}

		// The name here is what the push was told, such as :/fix the board, so only the end of the line is sure. A tag
		// that is deleted has only zeros.
		commit, there := ref[len(ref)-3], ref[len(ref)-2]
		if !strings.HasPrefix(there, "refs/tags/v") || strings.Trim(commit, "0") == "" {
			continue
		}

		cmd := exec.Command("mise", "run", "--locked", "journeys", commit)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("the journeys of %s: %w", there, err)
		}
	}

	return refs.Err()
}
