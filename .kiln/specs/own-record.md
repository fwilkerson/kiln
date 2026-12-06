# Spec 23: A change to a default lands without the developer

Status: Proposed

## Overview

kiln's own repository holds the defaults `kiln init` writes, and a `.kiln/` that `kiln init` wrote from them.
`TestOwnInitRecord` in `internal/kiln/init_test.go` fails the gate while `.kiln/generated/init.json` does not record
today's defaults. Only `kiln init` renews that record, and no session kiln runs may write under `.kiln/`. So a build
or a fix that changes a default cannot pass its gate, whatever its session does. This spec lets such work land with
no session of the developer's.

What showed the need:

- Spec 17, workflows. Its build stopped at its gate on this test, as `.kiln/specs/app-server.md` records.
- Spec 19, app-server. The developer's session committed the new default ahead of the build, as `3f7aa06`, so the
  build never met the test.
- Spec 20, daemon, on 2026-12-05. Its build added the `windows` key to the default `monitor.schema.json`, and
  stopped at its gate at 14:23. It waited until a `kiln tend` at 18:58, which committed the key ahead of the build,
  as `3fef4ec`.
- The `bugs` monitor, the same day. Its fix changed one sentence of the default `agents/verify.md`, and ended
  needs you at 14:23. The monitor stayed held until a `kiln tend` landed the fix at 19:22, as `f85c3ae`.
- Each repair was the same steps by hand: `go run ./cmd/kiln init`, the gate's commands, and one commit on main.
- The installed kiln cannot make the repair. A `kiln init` built before the change writes the older defaults, so
  the steps need the code of the checkout.
- Two files warn a session of the stop: `.kiln/monitors/inspect/agent.md`, and the bug's own file, which told its
  session to ask for the developer.

## Goals

- A build or a fix that changes a default, a preset or a shipped monitor passes its gate and lands.
- kiln's own `.kiln/` records the new defaults soon after, with no session of the developer's.
- A new default that conflicts with kiln's own edit of the file still reaches the developer.

## Non-goals

- A session that writes under `.kiln/`. The guard on `.kiln/` stays as it is.
- A change to what `kiln init` merges, or to the form of `init.json`.

## Open Questions

1. Whether kiln the program changes, or kiln's repository alone. No other project holds kiln's defaults in its
   source. The repository alone could move the rule from the gate to a monitor of its own, whose `command` runs
   `go run ./cmd/kiln init`. That is a change the developer asks for, with no spec. The program could instead run a
   command that `kiln.json` names on each build's commit, and keep what the command writes under `.kiln/`.
2. When kiln's own `.kiln/` must record a new default. Today the rule holds at each commit. It could hold in the
   commit that lands the work, or within one run of a monitor after it.
3. Whether the developer reads what `kiln init` merged before it lands. A monitor with `"mustAccept": true` waits
   for `kiln accept`. Without it, a merge with no conflict lands unread.

## Acceptance tests

### 1. A monitor's command renews what kiln init wrote

- **Given**: a project whose `.kiln/` is behind its preset's defaults, and a monitor whose command runs `kiln init`.
- **When**: `kiln monitor run` runs the monitor.
- **Then**: the fix lands, and `kiln status` no longer says that `.kiln/` is behind.

## Technical Plan

- This plan follows the lean for Open Question 1, the repository alone. Each line waits on that answer.
- `TestOwnInitRecord` leaves the gate. Its rule becomes the `check` of a monitor in `.kiln/monitors/`, which asks
  for a fix while `(*Repo).behind` in `internal/kiln/init.go` names anything stale.
- The monitor's `command` runs `go run ./cmd/kiln init`. A merge that leaves a conflict's marker must fail the
  fix's gate, so the fix stops and the developer tends it.
- Not yet read in the code: whether kiln keeps what a monitor's command writes under `.kiln/`, and whether the
  guard in `internal/kiln/guard.go` binds a command as it binds a session.
- `kiln status` prints the line test 1 reads, as `TestStatusSaysInitBehind` shows it.
- The warning in `.kiln/monitors/inspect/agent.md` goes, with the paragraph of `.kiln/specs/app-server.md` that
  tells of the stop.

## Alternatives Considered

### Commit each default ahead of its build

- **Pros**: No code changes. Specs 19 and 20 landed this way.
- **Cons**: The developer must foresee each default a build will change, and a monitor's fix gives no such notice.
- **Reason for Rejection**: It failed twice on 2026-12-05, for spec 20's build and for the `bugs` monitor's fix.

### Delete the test, and rely on kiln status

- **Pros**: One deletion. `kiln status` already says when `.kiln/` is behind.
- **Cons**: Nothing renews the record, so kiln's own agents run on old defaults until the developer runs `kiln init`.
- **Reason for Rejection**: Open, until Open Question 2 is answered.
