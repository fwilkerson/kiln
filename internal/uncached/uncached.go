// Package uncached finds the Go packages whose tests run again in each new checkout, though nothing changed. The check
// of the monitor uncached-go prints them, by kiln uncached.
//
// Go takes the result of a test from its cache where the test saw the same as before. A test that opens a file of its
// module saw one that no other checkout has, since Go goes by the file's path and time. So this tests two new clones,
// and names what Go still had to run in the second one.
package uncached

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/fwilkerson/kiln/internal/git"
)

// Find returns the packages whose results do not count in a new checkout of the commit that is checked out in dir, in
// the order of their names. It leaves out those whose tests take under a second.
//
// command runs the tests, and prints a line for each package as go test does. It is for sh, and runs at the top of a
// clone. "" stands for go test on all packages. Tests that fail are an error.
func Find(ctx context.Context, dir, command string) (again []string, err error) {
	var clones [2]string

	for i := range clones {
		var remove func() error
		if clones[i], remove, err = git.Clone(ctx, dir); err != nil {
			return nil, err
		}

		defer func() { err = errors.Join(err, remove()) }()
	}

	// After the loop, ran is of the second clone. The first run gives Go each result that it can keep for another
	// checkout, so what Go still ran in the second is what it could not keep.
	var ran map[string]time.Duration

	// least is the shortest time that the tests of each package took. A busy machine makes a run slower, and never
	// faster.
	least := map[string]time.Duration{}

	for _, clone := range clones {
		if ran, err = test(ctx, clone, cmp.Or(command, goTest)); err != nil {
			return nil, err
		}

		for name, took := range ran {
			if before, ok := least[name]; !ok || took < before {
				least[name] = took
			}
		}
	}

	for name := range ran {
		if least[name] >= worthwhile {
			again = append(again, name)
		}
	}

	slices.Sort(again)

	return again, nil
}

// goTest has Go leave the path of the checkout out of what it builds. It would otherwise build and run each test anew
// in every checkout.
const goTest = "go test -trimpath ./..."

// worthwhile is how long the tests of a package take at least for a session to be worth its cost.
const worthwhile = time.Second

// result matches the line that go test prints for a package whose tests passed, or that has none.
var result = regexp.MustCompile(`(?m)^(ok  |\?   )\t(\S+)\t(\S+).*\n?`)

// test runs the tests in a clone, and returns how long those took that Go did not have a result for, by package.
func test(ctx context.Context, clone, command string) (map[string]time.Duration, error) {
	var printed bytes.Buffer

	cmd := exec.CommandContext(ctx, "/bin/bash", "--posix", "-o", "pipefail", "-c", command)
	cmd.Dir, cmd.Stdout, cmd.Stderr = clone, &printed, &printed
	// mise refuses the config of a clone that nobody has trusted yet.
	cmd.Env = append(git.OutsideHook(os.Environ()),
		"MISE_TRUSTED_CONFIG_PATHS="+strings.Trim(os.Getenv("MISE_TRUSTED_CONFIG_PATHS")+":"+clone, ":"))
	// go deletes its temporary files where it is interrupted, and not where it is killed. A kiln that cuts this one off
	// kills it after a second, and the clones have to be gone by then.
	cmd.SysProcAttr = &unix.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return unix.Kill(-cmd.Process.Pid, unix.SIGINT) }
	cmd.WaitDelay = 500 * time.Millisecond

	err := cmd.Run()
	if cmd.Process != nil {
		_ = unix.Kill(-cmd.Process.Pid, unix.SIGKILL) // what the command left running, whose folder goes now
	}

	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(err, exec.ErrWaitDelay):
		err = nil // the command did well, and a program that it left running held on to the output
	}

	said := printed.String()
	if err != nil {
		return nil, fmt.Errorf("the tests have to pass in a new clone first. %s: %w\n%s", command, err,
			strings.TrimSpace(result.ReplaceAllString(said, "")))
	}

	results := result.FindAllStringSubmatch(said, -1)
	if len(results) == 0 {
		return nil, fmt.Errorf("%s names no package and its result, as go test ./... does. It printed:\n%s", command,
			strings.TrimSpace(said))
	}

	ran := map[string]time.Duration{}

	for _, r := range results {
		// It is (cached) where Go had the result, and [no test files] where there is nothing to run.
		if took, err := time.ParseDuration(r[3]); err == nil {
			ran[r[2]] = took
		}
	}

	return ran, nil
}
