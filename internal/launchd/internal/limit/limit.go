// Package limit holds how long launchd may take. It stands apart so that launchdtest can change it, and nothing else.
package limit

import "time"

// Wait is how long launchd may take to begin a job, or to end one that is at work. It kills one after 20 seconds.
var Wait = 30 * time.Second
