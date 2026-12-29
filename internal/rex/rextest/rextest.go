// Package rextest plays Rex for tests.
package rextest

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Fake writes a script that stands in for rex to a new folder, dir, and returns the file that its calls are written to
// as log. The script gets a request to [rex.Server] as arguments too, such as "screen block:1", and prints the answer.
// A test hands dir/rex to what it tests, and puts dir first in the PATH of the commands it runs, which leaves the tests
// beside it alone.
func Fake(t *testing.T, script string) (dir, log string) {
	t.Helper()
	dir = t.TempDir()

	log = filepath.Join(dir, "log")
	text := `#!/bin/sh
answer() {
echo "$*" >> '` + log + `'
` + script + `
}
[ "$1 $2" = "do -e" ] || { answer "$@"; exit; }
LC_ALL=C # so that ${#text} counts bytes
while read -r what id; do
	text=$(answer "$what" "$id"; echo .)
	case "$text" in *.) ;; *) exit 1 ;; esac # the script ended rex
	text=${text%.}
	printf '%s %d\n%s\n' "$what" ${#text} "$text"
done
`

	// Linux runs no file that is open for writing, as it would be in a program that a test beside this one starts now.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}

	return dir, log
}
