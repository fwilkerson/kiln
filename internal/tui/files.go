package tui

import (
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// named matches an absolute path where a line names one. That is at the line's start, or after a space, a quote, a
// backtick or an opening bracket. So it reads no path out of the middle of a relative one, such as internal/tui.
var named = regexp.MustCompile("(?:^|[\\s`'\"(\\[<])(/[^\\s`'\"()\\[\\]<>]+)")

// underline and underlineOff turn the underline on and off, and leave a line's colors as they are.
const (
	underline    = "\x1b[4m"
	underlineOff = "\x1b[24m"
)

// link underlines each absolute path in drawn that names a file on disk. It rewrites the lines of drawn in place. It
// answers each line's files, in the line's order, for a click on the line to open. A path that names no file stays
// as drawn.
func link(drawn []string) [][]string {
	files := make([][]string, len(drawn))
	for i, line := range drawn {
		for _, found := range named.FindAllStringSubmatch(ansi.Strip(line), -1) {
			// A path that ends a sentence is followed by the sentence's period, which is no part of the path.
			path := strings.TrimRight(found[1], ".,;:")
			if _, err := os.Stat(path); err != nil || slices.Contains(files[i], path) {
				continue
			}

			files[i] = append(files[i], path)
			drawn[i] = strings.Replace(drawn[i], path, underline+path+underlineOff, 1)
		}
	}

	return files
}
