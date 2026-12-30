# Breaking the code to see a test fail can take ten minutes for each break

A test that waits with `await.Until` gives up only shortly before `go test` does, which is after 10 minutes. That is
right where a machine is slow. But `CLAUDE.md` has each session break the code to see which test catches it, and a break
often means that what a test waits for never comes. The session then waits 10 minutes for each such break, where it was
seconds before e57d9c3 and eba86de.

## How it was seen

The job `run-one-report`, on 2026-12-30: it ran its breaks one after another from 10:07, each with
`go test ./internal/kiln ./cmd/kiln -count=1`. At 10:25 it was still at them. The run of that moment had gone on for
6:48 minutes, and `kiln.test` had used 6.5 seconds of processor time.

## What should happen

Whoever breaks the code hears within about a minute that a test caught it, without having to know why it would take
longer. The gate and the nightly run with the race detector stay as patient on a busy machine as they are now.
