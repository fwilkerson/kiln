# Spec 22: A finding that no session of a fix may answer

Status: Proposed

## Overview

In a monitor's fix with a verify session, no session can write a unit test of code the fix adds. The fix session
writes no test file. The verify session works in a clone of main, where that code does not exist, and the proof
refuses a test that does not compile at main. A project's rules can still ask for such a test. Its audit then reports
a finding that no session can answer, and the fix lands with the finding open.

What showed the need, in odh on 2026-12-05:

- odh's practices say "A snapshot test's events touch every field of the root". The `bugs` monitor's fix of
  `bugs/2026-12-05-03-counter-tickets-leave-the-board-without-notice.md` added a field to an aggregate root.
- Builds `edqsco22wuhg` and `kd57skg5izla` of that bug ran eight audits. Four reported that `TestCounterSnapshot`
  covered no notice. The fix session left the finding each time, and said it may write no test file.
- The developer's session added the test by hand, in odh's commit `e4fe9a3`.

The same night showed three more faults, which kiln's commits since have fixed:

- Each later audit read the whole fix again, and found something new each time, so the fix stopped out of rounds with
  its gate passing. Since `70bd476`, a later audit reads only what changed under the paths `reaudit` names.
- A move of main's tip released the stopped fix, and the next run built the same bug again, at the same cost. A
  stopped fix that an agent built now holds its monitor until its finding changes.
- A `kiln tend` session now starts by saying why the stop happened, and what caused it.

## Goals

- A finding that the workflow lets no session answer reaches the developer, apart from the findings a session got.
- No session spends a turn on a finding it may not answer.

## Non-goals

- A change to the proof, which takes only a test that fails at main.
- A change to what a project's audit counts as a finding.

## Open Questions

1. Whether the fix session may write a test file outside the acceptance paths and the test helpers, as a spec's
   build session may. That gives up the rule that the fix never adds a test that passes.
2. Whether kiln instead tells the audit which files no session of the fix may write. The audit would then report a
   finding on such a file apart from the rest.
3. Where a finding that no session got is shown: in the fix's landing commit, in `kiln status`, or in a notification.
4. Whether `kiln monitor run` prints why a fix stopped. Today it prints `stopped:` and the check's summary, and only
   `kiln status` says why.

## Acceptance tests

### 1. A finding on a test that no session may write reaches the developer

- **Given**: a monitor with a verify session, and an audit that reports one finding on a test file that the fix's
  code alone makes compile.
- **When**: the monitor's fix runs, and lands.
- **Then**: the developer can read that finding once the fix has landed.

## Technical Plan

- `guard.go` decides which files each session of a fix may write, by `kiln.json`'s `testFiles`, `testHelpers` and
  `acceptanceTests`.
- `fix.go` routes the audit's findings: to the verify session first, then to the fix session.
- The rest waits on the Open Questions, and on a session that shapes this spec.

## Alternatives Considered

### Leave it to a monitor that finds untested code

- **Pros**: No change to kiln. odh's `mutants` monitor reports code that no test holds.
- **Cons**: A project without such a monitor never learns of the finding. The fix session still spends a turn on it.
- **Reason for Rejection**: None yet. An answer to Open Question 3 may make this enough.
