// Package delta has the program delta draw changed lines, as the developer set it up for git.
//
//	d := delta.New(settings, dir) // nil where git's pager is another program
//	lines, err := d.Draw(ctx, "cart.go", hunks, 100, dark)
//
// What delta takes and prints changes with its releases, and stays in here.
package delta

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"

	"github.com/fwilkerson/kiln/internal/git"
)

// Settings are those of git's that [New] goes by.
var Settings = []string{"core.pager", "pager.diff", "delta.dark", "delta.light"}

// Delta is delta as the developer runs it.
type Delta struct {
	command string // as git has the shell run it
	dir     string
	themed  bool // whether their settings say if the terminal is dark
}

// Line is one line that delta drew, in colors.
type Line struct {
	Text string
	Hunk bool // whether it is the head of a hunk, or its first line where it needs no head
}

// New is delta as git's settings for the checkout dir name it, or nil where they name another pager, or none.
func New(settings map[string]string, dir string) *Delta {
	command := settings["core.pager"]

	switch only := settings["pager.diff"]; strings.ToLower(only) {
	case "", "true", "yes", "on", "1":
	default: // which may be false, or another pager
		command = only
	}

	for word := range strings.FieldsSeq(command) {
		if strings.Contains(word, "=") { // a variable for the program
			continue
		}

		if path.Base(strings.Trim(word, `"'`)) != "delta" {
			return nil
		}

		return &Delta{command: command, dir: dir, themed: settings["delta.dark"]+settings["delta.light"] != ""}
	}

	return nil
}

// Draw draws the hunks of a file, as git prints them. They must hold no control character but line breaks and tabs,
// since delta would drop some, and pass on others. A line stays whole, however long it is. Only where the developer has
// two versions stand side by side, each line is broken to fit into w columns.
func (d *Delta) Draw(ctx context.Context, name, hunks string, w int, dark bool) ([]Line, error) {
	args := []string{"-c", d.command + ` "$@"`, "sh", "--paging=never",
		"--file-style=omit", "--file-decoration-style=omit", // the board writes the title of each file itself
		"--hunk-header-style=#7d8590", "--hunk-header-decoration-style=omit", "--hunk-label=•",
		fmt.Sprintf("--width=%d", w),
		"--max-line-length=0", "--wrap-max-lines=unlimited"} // or delta cuts long lines

	switch {
	case d.themed:
	case dark:
		args = append(args, "--dark")
	default:
		args = append(args, "--light")
	}

	var out, failed bytes.Buffer

	cmd := exec.CommandContext(ctx, "sh", args...)
	cmd.Dir, cmd.Env = d.dir, git.OutsideHook(os.Environ())
	cmd.Stdin = strings.NewReader(fmt.Sprintf("diff --git a/%[1]s b/%[1]s\n--- a/%[1]s\n+++ b/%[1]s\n%[2]s\n", name,
		marked(hunks)))
	cmd.Stdout, cmd.Stderr = &out, &failed

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("delta: %w: %s", err, strings.TrimSpace(failed.String()))
	}

	drawn := strings.Trim(out.String(), "\n")
	if drawn == "" {
		return nil, errors.New("delta drew nothing")
	}

	var lines []Line

	head := false

	for text := range strings.SplitSeq(drawn, "\n") {
		head = head || strings.Contains(text, mark)
		if strings.Contains(text, noHead) {
			continue
		}

		lines = append(lines, Line{Text: strings.ReplaceAll(text, mark, ""), Hunk: head})
		head = false
	}

	return lines, nil
}

// mark stands in the head of each hunk that delta gets. It is for private use, so plain.Visible leaves none in a file.
const mark = string(rune(0xe000))

// noHead stands for the head of a hunk that needs none, since it is the start of the file.
const noHead = mark + mark

// hunkHead finds the head of a hunk: the line where it begins, and what git prints after that. Each line that a file
// holds has a sign before it.
var hunkHead = regexp.MustCompile(`(?m)^(@@ -[\d,]+ \+(\d+)[\d,]* @@) ?(.*)$`)

// marked puts the mark in the head of each hunk. delta draws no head that says nothing, so that one gets the number of
// its line.
func marked(hunks string) string {
	return hunkHead.ReplaceAllStringFunc(hunks, func(head string) string {
		parts := hunkHead.FindStringSubmatch(head)

		switch blank := strings.TrimSpace(parts[3]) == ""; {
		case blank && (parts[2] == "0" || parts[2] == "1"):
			parts[3] = mark
		case blank:
			parts[3] = "line " + parts[2]
		}

		return parts[1] + " " + mark + parts[3]
	})
}
