// Package monitor runs the check of a monitor, and tells what work it found. A look of the monitor goes by that, and so
// does the landing of what a session did about it.
//
// What a monitor is, and how its check has to print what it finds, [settings.Monitor] says. When one looks, and what
// gets a session, is up to internal/kiln.
package monitor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
)

// limit bounds one run of a check.
const limit = time.Hour

// Check runs the check of a monitor in dir, and returns the pieces of work that it found. since is the commit that the
// check gets as KILN_SINCE, or "".
func Check(ctx context.Context, m settings.Monitor, dir, since string) ([]string, error) {
	if m.Check == "" {
		return []string{""}, nil
	}

	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	var out, failed bytes.Buffer

	env := append(git.PlainPaths(os.Environ()), "KILN_SINCE="+since) // a line may be a path, as git ls-files prints it
	if err := shell.Run(ctx, dir, m.Check, &out, &failed, env...); err != nil {
		return nil, fmt.Errorf("the check failed: %w\n%s", err, plain.Tail(out.String()+failed.String(), 20))
	}

	return foundIn(m, out.String()), nil
}

// foundIn splits what the check of a monitor printed into pieces of work. It leaves out colors, and makes the rest
// valid UTF-8, which the book can give back as it is.
func foundIn(m settings.Monitor, out string) []string {
	out = strings.TrimSpace(plain.Text(strings.ToValidUTF8(out, string(utf8.RuneError))))
	if out == "" {
		return nil
	}

	if !m.Lines {
		return []string{out}
	}

	var items []string
	for line := range strings.Lines(out) {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(items, line) {
			items = append(items, line)
		}
	}

	return items
}
