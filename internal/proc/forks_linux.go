package proc

import "time"

// forks watches no fork, since Linux has no kqueue. A tree then looks again every treePoll.
type forks struct{}

func watchForks() forks { return forks{} }

func (forks) follow(int) {}

func (forks) wait(limit time.Duration) { time.Sleep(limit) }

func (forks) close() {}
