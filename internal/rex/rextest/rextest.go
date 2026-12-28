// Package rextest plays Rex for tests.
package rextest

import (
	"os"
	"path/filepath"
	"testing"
)

// Fake has a script stand in for rex, and returns the file that its calls are written to. The script gets a request
// to [rex.Server] as arguments too, such as "screen block:1", and prints the answer.
func Fake(t *testing.T, script string) (log string) {
	t.Helper()

	dir, log := FakeDir(t, script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return log
}

// FakeDir writes a script that stands in for rex to a new folder, dir, and returns the file that its calls are written
// to as log. It is for parallel tests, which cannot use [Fake], as that sets PATH for the whole process. Such a test
// puts dir first in the PATH of the commands it runs.
func FakeDir(t *testing.T, script string) (dir, log string) {
	t.Helper()
	dir = t.TempDir()

	log = filepath.Join(dir, "log")
	text := `#!/bin/sh
answer() {
echo "$*" >> '` + log + `'
` + script + `
}
[ "$1 $2" = "do -e" ] || { answer "$@"; exit; }
out='` + dir + `'/out.$$
while read -r what id; do
	answer "$what" "$id" > "$out"
	echo "$what" $(wc -c < "$out")
	cat "$out"
	echo
done
`
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}

	return dir, log
}
