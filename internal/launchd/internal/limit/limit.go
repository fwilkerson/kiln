// Package limit holds how long launchd may take. It stands apart so that launchdtest can change it, and nothing else.
package limit

import "time"

// Wait is how long launchd may take to begin a job, or to end one that is at work. It is more than 20 seconds, since
// launchd gives a job that long to end by itself before it kills it.
var Wait = 30 * time.Second
