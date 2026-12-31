// Package monitor says when a monitor looks for work, what work it found, and what of that gets a session. By what one
// asks:
//
//	Next     when may it look next, by its settings and its last look
//	Due      is that now
//	Check    what work is there. This runs the check of the monitor, and is all here that has an effect. The landing
//	         of what a session did about the work asks it too
//	Pick     which of that gets a session now, beside the jobs that the monitor has
//
// What a monitor is, and how its check has to print what it finds, [settings.Monitor] says. What it keeps from one look
// to the next is a [book.Watch]. internal/kiln goes by all this as it looks, and starts the sessions.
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

// limit bounds one run of a check.
const limit = time.Hour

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
