package scenariotest

import "errors"

// watchExit answers an error, since Linux has no kqueue to watch a process with.
func watchExit(int) error { return errors.New("no kqueue on Linux") }
