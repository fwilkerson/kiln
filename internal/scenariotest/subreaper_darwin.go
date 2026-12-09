package scenariotest

import (
	"fmt"
	"os"
)

// subreaperMain exits 2 on macOS, which has no subreaper. A script that runs subreaper starts with [!linux] skip.
func subreaperMain() int {
	fmt.Fprintln(os.Stderr, "subreaper: Linux alone has a subreaper")
	return 2
}
