# git has a package of its own

## Goals

- Someone who has never read the code finds all that kiln does with git in `internal/git`, and `go doc ./internal/git`
  tells them what that is.
- The flows read as kiln's own steps. Today `try`, `judge` and `guard` in `internal/kiln` name git's commands beside the
  decision on whether work lands. About 60 such calls stand in six files besides `repo.go`.
- Nobody can pass by what kiln has learned about git. Today comments ask for that: `gitList` is "the one way to read
  paths from git", and `changes` "the one way to ask" what changed. Outside of the package, there is then no other way.
- Nothing changes for the developer or a session.

## Non-goals

- The packages `job`, `landing`, `book` and `launchd`, which `ARCHITECTURE.md` names. Each gets a spec of its own.
- A way to use something else in place of git.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone looks for what kiln does with git

- **Given**: a reader who wants to know how kiln merges with no checkout, or how it moves main.
- **When**: they look at the folders in `internal/`, and run `go doc ./internal/git`.
- **Then**: they find both, on about one screen. Each name there says what it gives, in terms of commits, files,
  worktrees and main. No function takes the arguments of a git command.

### 3. Someone follows a landing

- **Given**: `try`, `judge` and `guard`.
- **When**: someone reads them.
- **Then**: they meet what kiln asks and what it decides, and no git command. A text that tells a person or a session
  which command to run stays.

### 4. Someone takes a shortcut

- **Given**: a change that has `internal/git` import another package of kiln's than `ask`, or has `internal/board`,
  `internal/claude` or `internal/rex` import `internal/git`.
- **When**: the checks of a commit run, and those of the gate.
- **Then**: they fail, and say which import is not allowed, and why.

## Constraints

- **Decision**: `git` knows no job, session, spec, report, monitor or setting of kiln's. Where a function needs both, as
  `since` and `onto` do for a job of which some landed already, kiln's part stays in `internal/kiln`, and asks git for
  the merge, the fork or the commit.
- **Decision**: a small interface over a deep package. How git is started, its environment, its locks, its exit codes
  and the form of its output stay inside. Export what a caller needs now, and nothing for later.
- **Decision**: ask who owns a thing before you export it, and take functions apart or rename them where that needs it.
  Two places where the owner is not plain: `hookVars` is knowledge about git that `script` needs, which runs the gate.
  And `ask.ErrMissing` reaches callers by way of `object`, though they asked git. The report says where else the owner
  was not plain, and what you chose.
- **Decision**: the tests run the real git, and nothing stands in for it.
- **Rule that is costly to break**: what is read and done within one `patiently` stays within one. `approve` reads the
  status and the branch, and commits. Between these, the developer's own git may check out another branch. And what
  `end` runs does not wait for another git, since the board does that before each look.
- **Rule that is costly to break**: the board looks each second. What such a look reads from git's objects starts no
  process, as today.
- **Limit**: the names of branches, refs and folders stay, and so do the keys and values in kiln's book and log.
- **Limit**: the row for `git` in `ARCHITECTURE.md` is brought up to date with the work.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
