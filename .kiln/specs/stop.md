# Spec 26: The developer stops a session through kiln

Status: Proposed

## Overview

The developer can stop a spec's build, or a monitor's fix, by its name. kiln ends the session at work on it, with each
process the session started. The work then waits, and starts again only when the developer says so.

Today no command does this. A session that kiln runs for `kiln monitor daemon` has no terminal, so no Ctrl-C reaches
it. The developer finds the process ID of its `kiln monitor run` with `ps`, and sends that process SIGINT. kiln then
kills the session's tree, as `internal/proc` says. The fix stays in the book, cut short, and the next
`kiln monitor run` drops it and starts the same fix anew.

What showed the need, in kiln on 2026-12-09:

- The `uat` monitor's fix, build `5x25io5eqtbv`, started its session at 13:34 UTC. The session printed nothing from
  14:35 to 21:25 UTC, while the Mac slept. `timeout` counts only the time the Mac is awake, so kiln killed nothing,
  as `kiln help hangs` says.
- `kiln status` said `uat: fix building`, and `next: wait for it to end`. It said neither how long the session had
  run nor when it last printed. The developer took the session for stuck.
- The developer wanted the newest kiln. `go run ./tools/install` refuses while any kiln drives a session.
- A SIGINT to the `kiln monitor run` ended the session, and each process it started. Within two seconds the daemon
  began its next look, since the hour had changed. That look dropped the fix, with its changes to two test files not
  yet committed. It then started a new session of the same fix, build `lazbe4k5jdm5`.
- The stop held only once `kiln monitor off uat` came before a second SIGINT.

## Goals

- The developer stops a spec's build, or a monitor's fix, with one command that takes its name.
- Once that command returns, no process the session started still runs.
- Stopped work starts again only by a command of the developer's.

## Non-goals

- A stop that lets the session end its turn, or commit its work, first. Each kill of kiln's is SIGKILL, at once.
- A change to what `timeout` counts.
- A command that stops `kiln monitor daemon`, which launchd keeps running.

## Open Questions

1. What record the stop leaves. The lean is the state `stopped` that exists, with the developer's stop as its why.
   `kiln tend`, `kiln queue` and `kiln monitor run <name>` then go on from it as they do today. A stopped fix
   already holds its monitor, and keeps its worktree. The other option drops the record, as an interrupt does today,
   which loses the session's work.
2. How the command reaches the kiln that drives the session. It may signal that kiln, by a process ID in the book,
   where `runner.PID` holds only a `kiln fire`'s today. Or it may write a request in the book, which the kiln at
   work reads, as it reads what `kiln monitor off` wrote.
3. What the command does once the kiln that drove the session is gone, while the session still runs. A kiln that
   SIGKILL ended kills nothing, and nothing records the session's process ID.
4. Whether the kiln that drove the session goes on to its next work. That is the next queued spec for `kiln fire`,
   and the next monitor that is due for `kiln monitor run`.
5. The command's name. `kiln stop <name>` fits the state it leaves. A key of `kiln tui` may do the same.
6. Whether `kiln status` and `kiln tui` show how long a session has run, and when it last printed. Either would
   have told a sleeping Mac from a hang here. It may be a spec of its own.

## Acceptance tests

### 1. A stop ends a fix's session, and each process it started

- **Given**: a monitor's fix, whose session started a process that outlives the session's shell.
- **When**: the developer runs `kiln stop <name>`.
- **Then**: neither the session nor that process runs, and `kiln status` shows the fix stopped.

### 2. A stopped fix waits for the developer

- **Given**: a monitor's fix that the developer stopped.
- **When**: the next `kiln monitor run` runs.
- **Then**: it starts no fix of that monitor.

### 3. A stop ends a spec's build

- **Given**: a spec that `kiln fire` builds.
- **When**: the developer runs `kiln stop <name>`.
- **Then**: the build's session does not run, and `kiln status` shows the spec stopped.

## Technical Plan

- `RunSession`, in `internal/proc`, kills a session's tree once its context ends. The tree is each process found by
  parent and by group. On macOS it is also each orphan whose working directory lies under the session's checkout. The
  stop ends that context, and adds no kill of its own.
- `cmd/kiln/main.go` ends a command's context on SIGINT and SIGTERM. `fixSettle`, in `internal/kiln/fix.go`,
  leaves an interrupted fix building. `dropLost`, in `internal/kiln/monitor_run.go`, drops it at the next run. So a
  stop needs a cause of its own, apart from an interrupt, that ends the work stopped.
- `internal/kiln/monitor_off.go` shows how one command changes what a kiln at work does, through the book.
- The rest waits on the Open Questions, and on a session that shapes this spec.

## Alternatives Considered

### Document the signal

- **Pros**: No change to kiln. A SIGINT to the kiln at work already kills the session's tree.
- **Cons**: The developer finds a process ID by hand. The daemon starts the same fix again at its next look, unless
  the monitor is off first. The fix's work is dropped.
- **Reason for Rejection**: The stop does not hold, and it loses the work, as 2026-12-09 showed.

### `kiln monitor off` ends the fix at work

- **Pros**: No new command. Off already keeps a monitor from running.
- **Cons**: Off lets a fix at work end today, which a developer may want. It stops no spec's build.
- **Reason for Rejection**: None yet. An answer to Open Question 5 may fold the two.
