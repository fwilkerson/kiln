// Package launchdtest plays launchd for tests, so that none changes what launchd runs on this Mac.
package launchdtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fwilkerson/kiln/internal/launchd/internal/limit"
)

// Fake has scripts stand in for launchctl and the login shell, and returns a home folder for the test. That folder
// lacks Library/LaunchAgents, as that of a new account may. A job runs once, as soon as launchd takes it. Three files
// in the home folder tell of launchd, or change what it does:
//
//   - loaded is there while launchd has a job, and is a copy of the job's file
//   - refuse, which a test creates, has launchctl take no job and let go of none
//   - broken, which a test creates, has the login shell fail
//
// Fake needs macOS, whose plutil reads the job's file.
func Fake(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	loaded := filepath.Join(home, "loaded")

	for name, text := range map[string]string{
		"launchctl": `#!/bin/sh
case "$1" in
print) [ -e '` + loaded + `' ] ;;
bootout) [ ! -e '` + home + `/refuse' ] && rm '` + loaded + `' ;;
bootstrap)
	[ ! -e '` + home + `/refuse' ] && [ ! -e '` + loaded + `' ] && cp "$3" '` + loaded + `' || exit
	of() { plutil -extract "$1" raw '` + loaded + `'; }
	export KILN="$(of EnvironmentVariables.KILN)"
	cd "$(of WorkingDirectory)"
	"$(of ProgramArguments.0)" "$(of ProgramArguments.1)" "$(of ProgramArguments.2)" > "$(of StandardOutPath)" 2>&1
	exit 0 ;;
esac
`,
		// Like fish, this shell gives the command no $0 of kiln's.
		"shell": `#!/bin/sh
[ ! -e '` + home + `/broken' ] || { echo no such option; exit 1; }
exec /bin/sh -c "$2"
`,
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	was := limit.Wait
	limit.Wait = 0 // since the script returns only once the job ended

	t.Cleanup(func() { limit.Wait = was })
	t.Setenv("HOME", home)
	t.Setenv("SHELL", filepath.Join(home, "shell"))
	t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))

	return home
}
