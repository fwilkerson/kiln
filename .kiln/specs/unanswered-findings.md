# Spec 22: A fix that answers its audit keeps its work

Status: Proposed

## Overview

A monitor's fix with a verify session can stop with a passing gate, and then lose its work, because of how kiln
counts the audit's later reads. This spec changes what such a read costs, and what happens to a stopped fix's work.

What showed the need, in odh on 2026-12-05. odh's `bugs` monitor says `"workflow": "verify-first"`. odh's
`kiln.json` says `"rounds": 3`, and its `reaudit` names each lasting acceptance test file, such as
`uat/counter_test.go` and `integration/counter_test.go`, and the helpers under `uat/uattest/`.

- The audit's findings go to the verify session first, which answers with test files alone. For a bug in the
  counter, those are the files `reaudit` names. So each answer to a finding on a test made the audit read the work
  again, and `reauditRound` in `internal/kiln/build.go` counted each read as a round of the fix's session.
- Each read was a new audit session over the same directories, and each found more. The fix's four audits reported
  4, 5, 5 and 2 findings.
- Build `edqsco22wuhg`, of `bugs/2026-12-05-03-counter-tickets-leave-the-board-without-notice.md`, stopped after
  116 minutes and $25.47. Its gate had just passed. kiln stopped it with "the work changed a path the audit must
  read, after its last round", since the answer to the fourth audit changed `uat/counter_test.go`.
- `kiln monitor run` printed only `bugs: stopped:` and the check's summary, not why it stopped.
- 20 minutes later another monitor's fix landed, which moved main. That released the hold on `bugs`. The next run
  dropped the stopped fix's branch and worktree, and started build `kd57skg5izla` on the same bug, from main. After
  its first audit, its verify session changed `uat/counter_test.go` too.
- The first build's commits stayed in odh's repository with no branch. Its last was `691f662`.
- The fix before it, build `jg2p7rpsym5v`, went the same way to round 3 of 3, and landed. Its last answer changed no
  path that `reaudit` names.

## Goals

- A fix whose gate passes does not lose its work because its sessions answered the audit.
- The developer can read why a fix stopped, from `kiln monitor run`'s output and from `kiln status`.
- A stopped fix's work stays where the developer can reach it until they take it or turn it away.

## Non-goals

- A change to what the audit reports, or to how a project chooses the paths `reaudit` names.
- A change to how a spec's build counts its rounds, unless an Open Question's answer asks for one.

## Open Questions

1. What an audit's later read costs when only the verify session's answer changed a path `reaudit` names. Today it
   costs the fix's session a round. It could cost nothing, cost the verify session a round of its own, or have a
   count of its own in `kiln.json`.
2. Where a fix goes when it is out of rounds and its gate passes. Today it stops. It could wait on its branch for
   `kiln accept`, as a fix with `"mustAccept": true` does, with the change no audit read named for the developer.
3. Whether a stopped fix outlives a change to main's tip. Today the monitor's next fix replaces it, and kiln removes
   its branch and worktree. It could hold the monitor until `kiln tend` or `kiln reject` takes it.
4. What a later audit reads. Today each is a new session that reads every directory again, and reports whatever it
   finds. It could read only what changed since the audit before it, as a landing's audit does.

## Acceptance tests

### 1. An answer to the audit's findings on the tests does not stop a fix whose gate passes

- **Given**: a monitor with a verify session, in a project whose `reaudit` names the test file its fix changes, and
  an audit that reports a finding on that test each time it reads the work.
- **When**: the monitor's fix runs, and the verify session answers each finding in that test file.
- **Then**: the fix does not end stopped while its gate passes.

## Technical Plan

- `findings` and `reauditRound`, in `internal/kiln/build.go`, decide when the audit reads the work again and what
  that costs. `reaudits` answers whether the work changed a path `reaudit` names since the audit last read it.
- `hold.go` holds a monitor by its last fix's outcome, and `monitor_run.go` drops a stopped fix.
- The rest waits on the Open Questions, and on a session that shapes this spec.

## Alternatives Considered

### Raise `rounds` in the project's `kiln.json`

- **Pros**: One line, in the project, with no change to kiln.
- **Cons**: Each round is one more audit, at about $2, and its answers. The audits' counts did not fall toward 0, so
  no number of rounds is sure to be enough. The number also raises the rounds of every other session.
- **Reason for Rejection**: It leaves the cause, which is that an answer to the audit counts against the fix.

### Take the acceptance test files out of the project's `reaudit`

- **Pros**: No later audit, so no round.
- **Cons**: A build's change to a lasting acceptance test would land with no audit reading it, which is what the list
  is for.
- **Reason for Rejection**: It trades the stop for work no audit read.
