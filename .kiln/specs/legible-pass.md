# Someone reads kiln's code without stopping to wonder

## Goals

- Each package of kiln has had one look by the skill `/legible`, and what it raised is fixed, or left for a stated
  reason. Agents wrote this code, and the developer is about to read it for the first time.
- The developer learns what such a look brings in settled code: what it raised, what became of it, and why.
- kiln does all that it did before.

## Acceptance tests

### 1. Each package had its look

- **Given**: the packages `.`, `cmd/kiln`, `docs`, `internal/board`, `internal/book`, `internal/claude`,
  `internal/claude/claudetest`, `internal/coprocess`, `internal/git`, `internal/githooks`, `internal/githooks/pre-push`,
  `internal/githooks/repair`, `internal/job`, `internal/job/jobtest`, `internal/journeys`, `internal/kiln`,
  `internal/landing`, `internal/landing/landingtest`, `internal/launchd`, `internal/launchd/internal/limit`,
  `internal/launchd/launchdtest`, `internal/monitor`, `internal/plain`, `internal/rex`, `internal/rex/rextest`,
  `internal/settings`, `internal/shell`, `plugin`.
- **When**: the work is ready.
- **Then**: `/legible` ran once on each, with its directory. The report has a table with a row for each package: how
  many finds, how many of them fixed, and how many left. Below it stands each find that was left, with the reason.

### 2. Nothing changed for a user

- **Given**: the code before and after.
- **When**: the tests and `mise run journeys` run, and someone compares what `kiln help` prints.
- **Then**: all pass, and the help is the same. The tests changed only in names.

### 3. The way in still holds

- **Given**: `ARCHITECTURE.md`, `CLAUDE.md` and the page of each package.
- **When**: someone looks up a name that stands there.
- **Then**: it is there in the code.

## Constraints

- **The developer has chosen already.** After a look at a package, `/legible` says to change nothing until the developer
  picks. They asked for the fixes with this page, so do not wait for them.
- **A find is an opinion.** Leave one that is wrong, or whose fix would read only differently and not better, and say
  so. Code that reads well stays as it is. A long function is fine if one can read it once and understand it.
- **No second look** on a package, and none on the range of this work. `/code-review` runs as always, after the fixes.
- **One commit for each package.** jig sorts declarations, so a function with a new name moves, and a diff over all
  packages would be hard to read. Where a new name reaches into other packages, that goes in the same commit.
- **Where things are was just settled.** No package gets another name, and nothing moves from one to another. If a find
  asks for that, leave it and put it in the report.
- **What `job` and `landing` protect stays as it is**, and so do the keys of `kiln.json` and of a monitor, and all that
  kiln prints or tells a session.
- **The text of `/legible` stays.** It comes from jig. If it raised something that it should not have, say so in the
  report, since jig's coordinator wants to know above all what was refused.
- Ask before you change anything else. File what else you find wrong with `/kiln:bug`.
