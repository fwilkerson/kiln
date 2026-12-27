# Wait for the developer only where they want to look first

## Overview

A spec that the developer approved is built, reviewed and checked, and then it is done: its work lands and nothing more
is asked of them. Only work that touches what they call sensitive waits, so that they can read it before it lands. One
accept lands it. Whatever turns out wrong later is a bug, like any other.

Today each spec asks for an accept after it has landed, to say that the developer tried it. Its tab stays open until
then, and LATELY lists it twice. Work that also changed other files in `.kiln/` or `.claude/` asks for two accepts.
While work waits, the board shows a part of the report above the session's screen, and neither the diff nor the spec, so
there is little to judge it by.

## Goals

- A spec's work that touches nothing sensitive lands and is over, as the fix of a bug is. Its spec goes with it.
- A project names the folders and the files that its developer wants to see before they change.
- A name in that list that guards nothing, such as a misspelled one, shows as trouble.
- Work that waits shows on the board what the developer needs to decide: why it waits, the session's report, the change
  and the spec.
- One accept is the last thing that a job asks of the developer.
- A job is one line under LATELY, which leads to all that it landed.
- The README, the help and what sessions are told say the same. Work that does not do what its spec said is a bug, for
  `/kiln:bug`. Another wish is a new spec, for `/kiln:shape`.

## Non-goals

- Trying a spec's work as a step of its own, and going on with its session after it landed.
- Comments on lines of the diff, or accepting a part of it. The developer tells the session what is wrong, as today.
- A count of the bugs that a spec's work left behind. The reports and their fixes stay in git for that.
- Every other reason to wait stays as it is, such as a question, work that was refused too often, a monitor with
  `ask: true`, or a file that the developer has changed on main.

## Acceptance tests

### 1. A spec that touches nothing sensitive

- **Given**: a spec that the developer approved with `kiln build`.
- **When**: its session ends its turn, and the work passes.
- **Then**: main holds the work, and no longer the spec. Nothing waits on the developer, and its tab closes as the tab
  of a fix does. LATELY lists the job once. Selected, that line shows the report, and the commits of the work with the
  files they changed, not only the commit that deletes the spec. The same holds for a fix and its bug's report.

### 2. A folder and a file that the project calls sensitive

- **Given**: a project whose `.kiln/kiln.json` holds `"ask": ["billing/", "internal/auth/token.go"]`.
- **When**: a build or the fix of a bug passes, and it changed, added, moved or deleted a file somewhere in `billing/`,
  or changed `internal/auth/token.go`.
- **Then**: main stays as it was. The job waits on the developer, and its row on the board names that file. Work that
  changed only `internal/auth/session.go` lands by itself.

### 3. Reading work before it lands

- **Given**: a build that waits since it changed one sensitive file and nine others, on a board of 80 columns and 24
  lines.
- **When**: the developer selects it.
- **Then**: in place of the session's screen, they see why it waits and the session's report, each once. With a key they
  get to the diff, which starts with the sensitive file, and to the spec. Either takes all the room between the head and
  the foot. There the arrows scroll to its end, and esc goes back to the report. For the fix of a bug, the bug's report
  stands in place of the spec.

### 4. One accept

- **Given**: the build of test 3.
- **When**: the developer accepts it, on the board or with `kiln accept`.
- **Then**: main holds the work, and no longer the spec. The tab closes at once, nothing waits, and LATELY lists the job
  once.

### 5. Main moved before the accept

- **Given**: work that waits, and a main that has moved so that the work no longer passes.
- **When**: the developer accepts it, and its session repairs it.
- **Then**: it lands without a second accept where its change to the sensitive files is the one that they accepted.
  Otherwise it waits again, and says that this change is another by now.

### 6. The developer wants something else

- **Given**: work that waits.
- **When**: the developer tells its session what is wrong, from the board.
- **Then**: the session goes back to work, and main has none of it yet. The new version waits for them where it still
  touches something sensitive, and lands by itself where it no longer does.

### 7. A name that guards nothing

- **Given**: a project that names `biling/`, and main holds no such path.
- **When**: the developer opens the board, or runs `kiln status`.
- **Then**: they see that this name matches nothing. Work goes on landing.

### 8. A spec that changed while it was built

- **Given**: a build at work, and a developer who revises its spec and commits that on main.
- **When**: the session ends its turn.
- **Then**: nothing lands yet, and the spec stays. The session hears that the spec changed, and builds what is new.

### 9. A build that could not do all of it

- **Given**: a build that cannot make one of the spec's acceptance tests hold.
- **When**: its session has done what it could.
- **Then**: it asks the developer before it ends its turn, and says what is missing. Nothing lands until they answer.

## Constraints

- **Decision**: the developer trusts the work. They put their time into the spec, and the gate and the review stand
  before main, and for a monitor's work also its check. A project that names no review has chosen to land on its gate
  alone. An accept is there for sensitive paths, and is no test of the work.
- **Decision**: `.kiln/` and `.claude/` are always sensitive, whatever a project names, since they hold the gate and
  what sessions are told. A build may still change its own spec without waiting. The board shows the spec as the
  developer approved it, and the diff shows what the build changed in it.
- **Decision**: the setting is `"ask"` in `.kiln/kiln.json`, a list of folders and files from the top of the repository.
  A monitor's `ask: true` has the same meaning for all of that monitor's work, so the two share the word.
- **Decision**: what kiln deletes itself never makes work wait: a finished spec, and a report that is fixed or needs no
  fix. What a session deletes counts like any other change.
- **Rule**: no change to a sensitive path lands that the developer did not have before them. An accept, on the board or
  with `kiln accept`, covers the sensitive change as it was when the job began to wait, whether or not they opened the
  diff. Any other sensitive change waits again.
- **Rule**: where the work still passes after kiln's own rebase, the accept holds. Where its session had to repair it,
  the change to the sensitive files has to be the same, with the lines around it and white space, and without line
  numbers. If in doubt, kiln asks again. For a monitor with `ask: true`, every file counts as sensitive.
- **Rule**: kiln reads the list from main, so no session can shorten it for its own work.
- **Rule**: kiln never deletes a spec that its build has not read. This holds too where telling the session failed the
  first time.
- **Decision**: kiln cannot tell whether a build is whole. So the build is told to ask, with the AskUserQuestion tool,
  and nothing else enforces test 9.
- **Decision**: main never holds a spec beside its finished work, just as kiln deletes a report that a commit names as
  fixed. The commit that deletes the spec says how to print it.
- **Decision**: the line under LATELY tells of the job's last landing. A drop or a `kiln done` shows there only where
  nothing of the job landed.
- **Limit**: this takes away more than it adds. The state of a landed spec that waits to be tried goes, with all that
  serves it.
- **Fact**: a job keeps what kiln says of it apart from what its session said, in `Note` and `Said`.
