# The way to main has a package of its own

## Goals

- Someone who has never read the code finds in `internal/landing` how work gets from the end of a turn to main. Today
  that stands in `finish.go`, `land.go` and `guard.go` of `internal/kiln`, among all else that kiln does.
- They read in `go doc ./internal/landing`, on about one screen, what has to be true before main moves, and in which
  order.
- `internal/kiln` keeps what one can ask of kiln, the sessions with their tabs, and when a monitor looks.
- Nothing changes for the developer or a session, but for the one thing under "Constraints".

## The interface

The developer approved this shape. A name may change where another says more, and the shape only if they agree.

One type, `Way`: the way to main in one repository. `New` makes it from the git repository and the book.

| When                              | Methods                                  |
|-----------------------------------|------------------------------------------|
| a turn ends                       | `EndTurn`                                |
| there is nothing to land          | `NothingToLand`                          |
| the session works                 | `Told`, `RanSkill`, `TooEarly`, `Reread` |
| after a kill, or an accept        | `CutOff`, `Land`                         |
| someone looks at the work         | `Diff`                                   |
| the job ends                      | `HasWork`, `Forget`                      |

The page of the package tells what has to hold before main moves, in this order: committed, reviewed, read, merged,
passed, seen. Then main takes the very commit that passed. If main moved meanwhile, all from "read" on has to hold once
more.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone asks what keeps work from main

- **Given**: a reader who wants to know what has to be true before main moves, or why a session was sent back.
- **When**: they look at the folders in `internal/`, and run `go doc ./internal/landing`.
- **Then**: they find it there, and need not read `internal/kiln` for it.

### 3. Someone takes a shortcut

- **Given**: a change that has `internal/landing` import `rex`, `claude` or `internal/kiln`.
- **When**: the checks of a commit run, and those of the gate.
- **Then**: they fail, and say which import is not allowed. For `rex` and `claude` they say why, as for `internal/git`
  in `.golangci.yml`. `internal/kiln` imports `landing`, so Go itself refuses that one, as an import cycle, before a
  rule of ours is read.

## Constraints

- **Decision**: `landing` speaks to no session, opens no tab and starts nothing that outlives the call. It returns what
  the session has to do, and `internal/kiln` tells it. It takes no function for that either, since nobody would see in
  `go doc` that a landing can open a tab.
- **Decision**: what both sides need goes to its owner, and is not passed in. `job` names the branch and the worktree of
  a job. `settings` has the paths of specs and reports, and what the key "ask" means. `shell` makes the clean checkout
  that commands run in, and first ends what a killed kiln left there. `plain` quotes text in a note. `book` answers
  where one job stands, and has a monitor leave an item alone, for a caller that decides when.
- **Decision**: a new package `monitor` runs the check of a monitor and returns what it found, for a look and for a
  landing. The developer agreed to it, and `ARCHITECTURE.md` has its row. When a monitor looks, and what gets a session,
  stays in `internal/kiln`.
- **Decision**: each lock is taken in one package. `landing` takes those of a landing, of the end of a turn and of main.
- **Change for a user**: work also lands while main lacks kiln's plugin. Today the hook fails there, and only a new
  session needs the plugin. The developer knows. Start a session only where main has it, as today.
- **Material**: a trial of all this is in the clone
  `/private/tmp/claude-501/s/770079500511/scratchpad/landing-design/clone`, on the branch `no-accept-lock`, and
  `/private/tmp/claude-501/s/770079500511/scratchpad/landing-design/landing.md` says what was decided against. Nobody
  reviewed it, and it is older than main. Take from it what is good. What it calls `Missing` is `Unsaid` on main, which
  does more: a job can be dropped and not gone yet, and a session that asks something hears kiln later. Main counts.
- **Decision**: `landing` names the jobs that a killed kiln left. Whether a session can hear something now, only Rex
  tells, so `internal/kiln` decides that.
- **Rule that is costly to break**: main takes only the commit that passed, and no word of a session counts for that.
- **Rule that is costly to break**: a landing that was cut off goes on, and lands once.
- **Limit**: what moves to the other packages comes first, in commits of its own, and each commit passes the checks.
- **Limit**: `ARCHITECTURE.md` and the pages of the packages that got something are brought up to date with the work.
- **Limit**: run `mise run journeys` once all of it stands.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
