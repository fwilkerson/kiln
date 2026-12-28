// Package deps finds what a project depends on that is out of date: Go and the modules in go.mod, the tools in
// mise.toml, and the actions in the workflows of GitHub Actions. The check of the monitor deps prints it, by kiln deps.
//
// A dependency is out of date once a newer version has been out for 7 days, or once a newer one fixes a vulnerability
// that affects the project. [dependency.raise] decides that alike for all kinds. Each kind has a file here that turns
// the words of go, mise or GitHub into a [dependency].
//
// What cannot be asked is an error, and never passes for what is up to date.
package deps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// LeftOut is the file in which a project notes what it does not raise, and why. It is a JSON object that has the
// reason by the line that [Find] gave, up to the bracket.
const LeftOut = ".kiln/left-out.json"

// Find returns a line for each dependency that is due in the checkout that holds dir, and each line that command
// prints. command is for sh, runs at the top of the checkout, and may be "". What the project left out is not among
// them.
func Find(ctx context.Context, dir, command string) ([]string, error) {
	l := look{dir: dir, now: time.Now(), web: &http.Client{Timeout: 30 * time.Second}}

	top, _, err := l.run(ctx, nil, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}

	l.dir = strings.TrimSpace(top)

	notes, err := readNotes(l.dir)
	if err != nil {
		return nil, err
	}

	var (
		wait                           sync.WaitGroup
		modules, tools, actions        []dependency
		theirs                         string
		goErr, miseErr, hubErr, ownErr error
	)

	wait.Go(func() { modules, goErr = l.modules(ctx) })
	wait.Go(func() { tools, miseErr = l.tools(ctx) })
	wait.Go(func() { actions, hubErr = l.actions(ctx) })
	wait.Go(func() {
		if command != "" {
			theirs, _, ownErr = l.run(ctx, nil, "/bin/bash", "--posix", "-o", "pipefail", "-c", command)
		}
	})
	wait.Wait()

	if err := errors.Join(goErr, miseErr, hubErr, ownErr); err != nil {
		return nil, err
	}

	var lines []string

	for _, d := range slices.Concat(mergeGo(modules, tools), actions) {
		r, err := d.raise(l.now, notes)
		if err != nil {
			return nil, err
		}

		if r != nil {
			lines = append(lines, r.String())
		}
	}

	for line := range strings.Lines(theirs) {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(notes, key(line)) {
			lines = append(lines, line)
		}
	}

	return lines, nil
}

// look is one search for what is out of date.
type look struct {
	dir string // the top of the checkout
	now time.Time
	web *http.Client
}

// notes are the lines in [LeftOut].
type notes []string

// run runs a program at the top of the checkout. It returns what that printed also where it failed.
func (l look) run(ctx context.Context, env []string, name string, args ...string) (out, warned string, err error) {
	var stdout, stderr bytes.Buffer

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = l.dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err = cmd.Run()
	if err != nil {
		err = fmt.Errorf("%s: %w\n%s", shorten(name, args), err, why(stderr.String()))
	}

	return stdout.String(), stderr.String(), err
}

// key is the part of a line that a note repeats. What follows it changes with what the project has now.
func key(line string) string {
	what, _, _ := strings.Cut(line, " (")
	return strings.TrimSpace(what)
}

// mergeGo is the modules and the tools in one list, with one dependency for the Go that go.mod names and the newest
// that mise.toml names, so that both get the same version. Its flaws are those of go.mod's side, which looks at the
// code.
func mergeGo(modules, tools []dependency) []dependency {
	i := slices.IndexFunc(modules, func(d dependency) bool { return d.name == goName })
	// Of several versions in mise.toml, the older ones stay on purpose, and only a flaw raises them.
	j := slices.IndexFunc(tools, func(d dependency) bool { return d.name == goName && !d.flawsOnly })

	if i >= 0 && j >= 0 {
		modules[i].uses = append(modules[i].uses, tools[j].uses...)
		tools = slices.Delete(tools, j, j+1)
	}

	return slices.Concat(modules, tools)
}

func readNotes(top string) (notes, error) {
	text, err := os.ReadFile(filepath.Join(top, LeftOut))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	var why map[string]string
	if err := json.Unmarshal(text, &why); err != nil {
		return nil, fmt.Errorf("%s: %w", LeftOut, err)
	}

	var all notes

	for line, reason := range why {
		if strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("%s: %q has no reason", LeftOut, line)
		}

		all = append(all, key(line))
	}

	return all, nil
}

// shorten is the command line of a program for an error message, cut after 100 bytes, since one that asks for the age
// of many versions is long.
func shorten(name string, args []string) string {
	const most = 100

	line := strings.Join(append([]string{filepath.Base(name)}, args...), " ")
	if len(line) > most {
		line = strings.ToValidUTF8(line[:most], "") + "…"
	}

	return line
}

// why is the start of what a program said as it failed, without the warnings on the way there.
func why(stderr string) string {
	const most = 5

	var said []string

	for line := range strings.Lines(stderr) {
		if !strings.Contains(line, " WARN ") && !strings.HasPrefix(line, "go: downloading ") && len(said) < most {
			said = append(said, strings.TrimRight(line, "\n"))
		}
	}

	return strings.Join(said, "\n")
}
