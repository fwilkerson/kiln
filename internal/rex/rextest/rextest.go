// Package rextest plays Rex for tests.
package rextest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/fwilkerson/kiln/internal/shell"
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

// FirstOnPath runs the tests of a package with the programs in dir first on PATH. It then ends all that the tests
// started and left running, such as a kiln, which would find the developer's rex on PATH once dir is deleted. macOS
// hides the environment of its own programs, so a shell whose kiln is gone already goes on.
func FirstOnPath(dir string, run func() int) (code int) {
	mark := shell.NewMark()
	name, value, _ := strings.Cut(string(mark), "=")

	err := errors.Join(os.Setenv(name, value),
		os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH")))
	if err != nil {
		panic(err)
	}

	code = run()

	if err := mark.EndAll(); err != nil {
		panic(err)
	}

	return code
}

// WithoutRex runs the tests of a package while a script hides the rex on PATH, which is the developer's, and would open
// tabs in the Rex they work in. The script only notes its calls. If there are any, from a test or from a program that
// it started, the tests fail. A test that needs an answer brings its own rex, by [Fake].
func WithoutRex(run func() int) (code int) {
	dir, err := os.MkdirTemp("", "kiln-rex-")
	if err != nil {
		panic(err)
	}

	defer os.RemoveAll(dir)

	calls := filepath.Join(dir, "calls")
	text := "#!/bin/sh\necho \"rex $1 $2, in $PWD\" >> '" + calls + "'\nexit 1\n"

	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(text), 0o755); err != nil {
		panic(err)
	}

	code = FirstOnPath(dir, run)

	switch made, err := os.ReadFile(calls); {
	case err == nil:
		fmt.Printf("FAIL: the tests ran rex from PATH. A script stood in for the developer's, and got:\n%s", made)
		return 1
	case !errors.Is(err, os.ErrNotExist):
		panic(err)
	}

	return code
}
