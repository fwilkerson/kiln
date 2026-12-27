# The rules for accepts and landings stand in one place

## Goals

- Whoever changes when an accept or a landing starts, goes on or ends does so in one place.
- An event cannot leave part of a job as it was by oversight. That broke the rule for accepts three times: 07c7078,
  49d5eb2 and 706827b.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. Someone reads the rules

- **Given**: a person who knows kiln, and not this code.
- **When**: they ask what becomes of a job's accept, its landing and its review where the developer accepts, a person or
  kiln speaks to the session, a turn ends, work passes the gate, lands or is refused, the session cannot be told, or its
  tab closes or never starts.
- **Then**: one place answers for each of these. The code for hooks, landings and commands names what happened, and sets
  none of that itself. What asks whether a job is landing, or was accepted, asks it in one way.

### 2. Someone breaks a rule

- **Given**: the finished code, with one of these rules changed at a time.
- **When**: the tests run.
- **Then**: one fails for each rule, and says which. It needs no git, no Rex and no Claude Code.

### 3. Nothing else changed

- **Given**: the tests of `internal/kiln` and `internal/board` as they are before this work.
- **When**: they run on the finished code, and `mise run journeys` does.
- **Then**: all pass, and no test expects anything else than before. The report names each test that had to change, and
  why.

## Constraints

- **Fact**: these rules now stand in `book.go`, `finish.go`, `hook.go`, `job.go`, `land.go` and `look.go`, as writes and
  checks of `State`, `Lands`, `Accepted`, `Held`, `Reviewed`, `Rounds`, `Told` and `Prompts`. `look.go` also compares
  `Note` with a sentence that is meant for the developer.
- **Limit**: words that arrive just as a turn or a landing ends must still count. That is decided while the book is
  locked, and has to stay so.
- **Limit**: what `land.go` does with git stays as it is. So do the many meanings of `Changed`, and how kiln tells which
  version of a spec or a report was read.
- **Decision**: where today's code does something wrong or contradicts itself, keep it as it is, and report it in
  `bugs/`. If the work cannot go on without another behavior, stop and ask the developer.
