# A project can have more than one review, and kiln runs /legible on each job

## Overview

A job's work lands only once the review that `kiln.json` names has run on it. The developer now also wants `/legible` on
each job that changes Go code. It raises names, comments and small functions that make a reader stop. In six jobs of jig
a look cost $0.11 to $0.25, and its 17 finds were fixed before the work landed, by the session that knew the code.

## Goals

- A project names as many reviews as it wants, and each has run on a job's work before that lands.
- In this project, these are `/legible` and then `/code-review medium`.

## Non-goals

- Another default. `kiln init` goes on to set `/code-review medium` alone, since `/legible` comes from jig, and only for
  Go.
- A review that kiln starts itself. The session does, as now.

## Acceptance tests

### 1. Both have run

- **Given**: a project with two reviews.
- **When**: a session builds a spec.
- **Then**: it is told of both in their order, and its work lands once it has heard what each found.

### 2. One is lacking

- **Given**: a session that ran only one of them.
- **When**: it ends its turn.
- **Then**: its work does not land, and it hears which one is lacking, and on what.

### 3. Fixes need no other review

- **Given**: a session that fixed what the first found, had the second look, and fixed what that found.
- **When**: it ends its turn.
- **Then**: the work lands with no further review. The second saw the fixes of the first.

### 4. The developer asks for more

- **Given**: work that had both reviews.
- **When**: the developer asks the session for something else.
- **Then**: what is new needs both, once each.

### 5. A job without Go code

- **Given**: this project, and a job that changes only Markdown.
- **When**: the session runs `/legible` on it.
- **Then**: that ends at once with one line, and the work lands.

## Constraints

- **Decision**: the key `review` in `kiln.json` holds a list, as `gate` does. A lone string is no longer taken.
- **Decision**: a monitor with `review: false` has none of them.
- **Decision**: here, the weekly monitor `.kiln/monitors/legible.md` goes, since each job has the look now.
- **Fact**: `/legible` runs as a fork that the session waits for, and takes a range of commits as its argument. Its text
  comes from jig, whose next version brings it with `jig init`, so leave `.claude/skills/legible` as it is.
- **Fact**: the job `coordinator` works on `internal/settings` and `internal/kiln` at the same time.
- **Limit**: two real sessions at most.
