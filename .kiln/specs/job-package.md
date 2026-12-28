# The rules of a job have a package of their own

## Goals

- Someone who has never read the code finds in `internal/job` what a job is, whom it waits for, and when its work may
  land. Today that is `rules.go`, and parts of `book.go`, `look.go`, `guard.go` and `finish.go` in `internal/kiln`.
- The rules hold because nothing else can change a job, and not because a comment asks for that. Today any code of
  `internal/kiln` can write each field, and about ten lines outside `rules.go` write some.
- `book` and `landing`, which move later, can use the rules without calling back into `internal/kiln`.
- Nothing changes for the developer or a session.

## The interface

The developer approved this shape. A name may change where another says more, and the report then says which and why.

A `Job` has private fields. It changes only by a method that says what happened to it:

| Who         | What happened                                                                            |
|-------------|------------------------------------------------------------------------------------------|
| a person    | `Accept`, `Told`, `Drop`                                                                 |
| the session | `SessionStarted`, `RanSkill`, `HeardBack`, `BrokeOff`, `Closed`, `Died`, `NothingToLand` |
| its turn    | `TurnEnded`, `Decide`, `Remind`, `NotTold`, `StaysOver`                                  |
| its landing | `Passed`, `WasOnMain`, `Settled`                                                         |
| its spec    | `MustRead`, `HasRead`, `FoundVersions`                                                   |
| its tab     | `Opens`, `Opened`, `Reopened`, `LeftWork`, `WordsArrived`                                |

`WordsArrived` is for words that reached the tab, and `StaysOver` for a turn with nothing to land after the job was
over. Each only makes `Changed` now.

`New` makes a job from a `Task`, which is what the job is for and how its session begins. `TakeLines` hands its lines to
the book. The book keeps a job as JSON, so `UnmarshalJSON` is the one way past the rules, for a job that was kept.

`Facts` is a copy of where a job stands, and shares nothing with it. It answers what others ask: `Kind`, `Over`,
`Report`, `NeedsSession`, `Needs`, `OwesReview`, `Accepts`, `MayLand`, `Landing`, `LandsNow`, `MayReopen`, and in
`AcceptCovers` what an accept covers once kiln has put the work on a newer main.

Values that go in or out: `Pass` for the work that last passed the gate, `OnMain` for what main got of the job so far,
`Change` for what the developer wants to see before it lands, `Verdict`, `Review`, and `Line` for what a change adds to
the log.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone looks for when work may land

- **Given**: a reader who wants to know what an accept covers, or what a word to the session does to a landing.
- **When**: they look at the folders in `internal/`, and run `go doc ./internal/job`.
- **Then**: they find what can happen to a job on one screen, by who or what it comes from. The rest is in that package
  alone, and none of it speaks of git, Rex, Claude Code or files.

### 3. Someone takes a shortcut

- **Given**: a change outside of `internal/job` that sets the state of a job, its accept or its landing.
- **When**: it is compiled.
- **Then**: that fails. Where `internal/job` imports another package of kiln's, the checks of a commit and those of the
  gate fail, and say why, as for `internal/git` in `.golangci.yml`.

### 4. A job is dropped

- **Given**: a job at work, and `kiln wait` on it.
- **When**: the developer drops it.
- **Then**: the log says so once, and `kiln wait` ends with 4. A test holds this, since none does today.

## Constraints

- **Decision of the developer**: private fields, and `Facts` as a copy.
- **Decision**: a job keeps the lines that its changes add to the log, and the book takes them as it saves. So no caller
  can forget to log. A dropped or ended job leaves the book in the very update that logs its end, so the book takes the
  lines of a job before it deletes it.
- **Decision**: a `Verdict` names no state. That follows from the rest: a commit on main, else a held change, else a
  note, else the session only said something.
- **Decision**: these stay in `internal/kiln`: when a monitor is due and what it may start, an event of the log, which
  is also about monitors and gates, the words on why a change waits, and what a tab shows. For `Needs`, kiln says
  whether the tab asks, wants a permission or stopped.
- **Decision**: whoever makes a job says which file it is for, so that `job` knows no folder.
- **Decision**: tests that need a job in some state make it by one helper beside the package, as `claudetest` and
  `rextest` are, and by no exported constructor. About 35 lines in eight files of tests set such fields now.
- **Rule that is costly to break**: all of the table of fates in `rules.go`, and each case of `rules_test.go`. No held
  change and one with nothing to see in it differ, and so do no accept and an accept of nothing.
- **Rule that is costly to break**: three moments that look alike and are not. That a tab is about to open is noted
  before Rex is asked, that it opened is noted after, and a session may start in between and name its tab, which leaves
  `Changed` alone. Work that is found on main, since a kiln was killed before it noted that, logs nothing, and the
  landing goes on. A job is only lost for work it left behind once it is over.
- **Limit**: the words and the form of kiln's log stay. The form of a job in the book may change, since a new kiln is
  installed only while no job is open. What the book holds of monitors stays.
- **Limit**: the row for `job` in `ARCHITECTURE.md` is brought up to date with the work.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
