// Command release holds the two steps of a release of kiln that are its own. go tool jig release does all others, and
// runs these through the tasks build-release and try-release of mise.toml:
//
//	mise run build-release v0.2.0 <folder>    # in a checkout of that tag: builds what goes on the release
//	mise run try-release v0.2.0               # once it is out: gets kiln as the README says, and tries it
//
// The first one publishes nothing, and leaves these in the folder:
//
//	kiln_darwin_amd64.tar.gz    kiln, LICENSE and README.md, in a folder with the archive's name
//	kiln_darwin_arm64.tar.gz
//	checksums.txt               shasum -a 256 -c checksums.txt
//
// No name holds the version, so releases/latest/download/<name> always serves the newest.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

// checksums is the file with the SHA-256 of each archive.
const checksums = "checksums.txt"

// command runs a program in a folder, with some variables added to the environment, and returns what it prints.
func command(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), env...)

	said, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w\n%s", strings.Join(cmd.Args, " "), err, bytes.TrimSpace(said))
	}

	return string(said), nil
}

func run(ctx context.Context, args []string) error {
	switch {
	case len(args) == 3 && args[0] == "build":
		return build(ctx, ".", args[1], args[2])
	case len(args) == 2 && args[0] == "try":
		return try(ctx, args[1])
	}

	return errors.New("usage: mise run build-release <version> <folder>, or mise run try-release <version>")
}
