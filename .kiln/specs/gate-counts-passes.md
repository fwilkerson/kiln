# The gate counts the tests that a session just passed

## Goals

- A landing waits about a second for tests that its session passed on the same content, though the gate runs in another
  checkout. Today it waits about 17.
- No broken work lands because of it.

## Acceptance tests

### 1. The session passed the tests

- **Given**: a session changed `internal/kiln`, and its commit hook passed the tests. main has not moved since.
- **When**: the gate runs in kiln's own checkout.
- **Then**: it runs none of those tests again, and takes 1 to 2 seconds on a quiet machine.

### 2. The work is broken

- **Given**: work whose docs are false, whose `docs/board.svg` is stale, that lacks a file which the session never
  committed, or that lacks a fix which the session left unstaged.
- **When**: the gate runs.
- **Then**: it fails for each of the four, also where the session's own tests passed.

### 3. Someone reads what counts

- **Given**: a session that opens `CLAUDE.md`.
- **When**: it reads how to run the tests.
- **Then**: that says which results the gate takes, and it is true.

## Constraints

- **Decision**: the gate trusts a pass from a session's worktree on the same content. So a flaky test gets no second run
  there. The monitor `flaky-go` looks for those each night.
- **Fact**: Go keys a test's result on the path and time of each file in the module that the test opens, and on its
  folder where it changes that. Only `internal/board`, `internal/checks` and `cmd/kiln` do either. Measured on
  2026-12-27, together with `-trimpath`: 1.1 seconds in place of 17.3, three runs each.
- **Limit**: this changes this repository's tests and tasks, and not what kiln does. What else is found to be wrong
  becomes a report in `bugs/`.
