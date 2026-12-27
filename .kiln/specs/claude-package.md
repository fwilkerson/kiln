# Claude Code has a package of its own

## Goals

- What depends on how Claude Code looks and behaves is in one package, as it is for Rex in `internal/rex`: its events
  and the texts in them, what its screen shows, and how it is started and spoken to. A new release of it then changes
  only that package.
- What is left in `internal/kiln` reads as kiln's own rules. Today `job.go` has the reading of an input box beside the
  rules for an accept.

## Non-goals

- Any change to what kiln does or shows.
- A way to run another agent in place of Claude Code.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Claude Code draws something in another way

- **Given**: a release of Claude Code with another input box, another question or another text in an event.
- **When**: someone adapts kiln to it.
- **Then**: they change that one package and its tests. Its folder `claudetest` plays Claude Code for the tests of the
  other packages, so those stay as they are. Only an event or a tool with another name also changes
  `plugin/hooks/hooks.json`, from which Claude Code itself reads what to tell kiln.

## Constraints

- **Fact**: the job `events` is at work on how `internal/kiln/job.go` reads a question, and may land first. What it adds
  of that kind belongs in the package too.
