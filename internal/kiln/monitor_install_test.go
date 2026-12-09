package kiln

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/fwilkerson/practices/claim"
)

// TestInstallAgain holds that kiln monitor install loads its job once launchd has removed the job installed before.
// launchd refuses a bootstrap of the job until then. The stand-in launchctl refuses the first two.
func TestInstallAgain(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("kiln monitor install needs launchd, which only macOS has")
	}

	r, _ := scratchRepo(t)
	bin := t.TempDir()
	writeAll(t, bin, map[string]string{"launchctl": `#!/bin/sh
[ "$1" = bootstrap ] || exit 0
echo bootstrap >>"$0.calls"
[ "$(grep -c . "$0.calls")" -le 2 ] || exit 0
echo 'Bootstrap failed: 5: Input/output error' >&2
exit 5
`})
	shell(t, bin, "chmod +x launchctl")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	var out strings.Builder
	err := r.MonitorInstall(t.Context(), &out)
	calls := shell(t, bin, "grep -c . launchctl.calls")
	if !claim.Holds(err == nil, strings.HasPrefix(out.String(), "installed "), calls == "3") {
		t.Errorf("kiln monitor install: %v, after %s bootstraps, and it said:\n%s\nwant the job installed by the "+
			"third bootstrap", err, calls, out.String())
	}
}
