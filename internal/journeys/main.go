// Command journeys takes kiln through what its users do most, in the real Rex and the real Claude Code. A script stands
// in for the model, so no tokens are used, and nothing reaches Anthropic.
//
//	mise run journeys            # with the kiln of this checkout
//	mise run journeys v0.2.0     # with the kiln of a commit
//
// It prints a line for each journey. That of one that failed says what it waited for. Below it stands what the board
// and the other tabs showed then. The line holds nothing that changes from run to run, since the monitor journeys takes
// it for the work to do. What the journeys start lives in a folder of its own, and goes with it however they end.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == sweepArg {
		sweep(os.Args[2])
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	go func() {
		// A signal to mise or to go run alone does not get here, and only leaves this process to another parent.
		for parent := os.Getppid(); os.Getppid() == parent; {
			time.Sleep(200 * time.Millisecond)
		}

		stop()
	}()

	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "journeys:", err)
		os.Exit(1)
	}
}

// build makes the kiln to try, from a commit or from this checkout.
func build(ctx context.Context, dir, program, commit string) error {
	source, err := os.Getwd()
	if err != nil {
		return err
	}

	if commit != "" {
		source = filepath.Join(dir, "source")
		if err := os.Mkdir(source, 0o755); err != nil {
			return err
		}

		packed := filepath.Join(dir, "source.tar")
		if err := command(ctx, "", "git", "archive", "--output", packed, commit); err != nil {
			return err
		}

		if err := command(ctx, source, "tar", "-xf", packed); err != nil {
			return err
		}
	}

	return command(ctx, source, "go", "build", "-o", program, "./cmd/kiln")
}

func command(ctx context.Context, dir, name string, args ...string) error {
	var said bytes.Buffer

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &said, &said
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, args[0], err, said.String())
	}

	return nil
}

func run(ctx context.Context, args []string, out io.Writer) (err error) {
	if len(args) > 1 {
		return errors.New("it takes one commit at most, whose kiln to try")
	}

	for _, program := range []string{"claude", "git", "lsof", "rex"} {
		if _, err := exec.LookPath(program); err != nil {
			return err
		}
	}

	// The path of a socket may have only 104 bytes, and a temporary folder of macOS takes half of them.
	dir, err := os.MkdirTemp("/tmp", "kiln-journeys-")
	if err != nil {
		return err
	}

	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}

	clean, err := startCleaner(dir)
	if err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}

	defer func() { err = errors.Join(err, clean()) }()

	program := filepath.Join(dir, "bin", "kiln")
	if err := build(ctx, dir, program, strings.Join(args, "")); err != nil {
		return err
	}

	var all sync.WaitGroup

	ends := make([]error, len(journeys))
	for i, j := range journeys {
		all.Go(func() {
			s := newStage(ctx, filepath.Join(dir, fmt.Sprint(i+1)), program, j.scripts...)
			if s.err == nil {
				j.steps(s)
			}

			ends[i] = s.err
		})
	}

	all.Wait()

	if ctx.Err() != nil {
		return errors.New("the journeys were cut off")
	}

	failed := 0

	for i, j := range journeys {
		if ends[i] == nil {
			fmt.Fprintf(out, "passed: %s\n", j.name)
			continue
		}

		failed++

		fmt.Fprintf(out, "failed: %s: %v\n", j.name, ends[i])
	}

	if failed > 0 {
		return fmt.Errorf("%d of %d journeys failed", failed, len(journeys))
	}

	return nil
}
