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
	dir := t.TempDir()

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

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return log
}
