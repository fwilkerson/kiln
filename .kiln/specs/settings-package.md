# What the project tells kiln has a package of its own

## Goals

- Someone who has never read the code finds in `internal/settings` all that a project can set: `.kiln/kiln.json` and the
  monitors in `.kiln/monitors/`, what each key means, and what kiln does without it. Today that stands in `repo.go` and
  `monitor.go`, between other things.
- `landing`, which moves later, can take the settings without calling back into `internal/kiln`.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone looks for a setting

- **Given**: a reader who wants to know what `ask` or `recheck` does, or what kiln says to a key that it does not know.
- **When**: they look at the folders in `internal/`, and run `go doc` on `internal/settings` and its types.
- **Then**: they find it there. How the files are read and taken apart stays inside.

### 3. Someone takes a shortcut

- **Given**: a change that has `internal/settings` import another package of kiln's than those its rule names.
- **When**: the checks of a commit run, and those of the gate.
- **Then**: they fail, and say which import is not allowed, and why, as for `internal/git` in `.golangci.yml`.

## Constraints

- **Decision**: `settings` holds what the project wrote, and knows no job, session or book. It runs nothing.
- **Decision of the developer**: when a monitor is due, how many sessions it may start and on what, stays in
  `internal/kiln`. These functions take a monitor from then on, as `due`, `free`, `pick`, `job` and `look` do today.
- **Decision**: that main has to hold kiln's plugin stays in `internal/kiln` too. It is no setting.
- **Decision**: where the owner is not plain, ask who knows the most of it, and say in the report what you chose. Two
  such places: `validateName` is for monitors and specs, and is about what can name a branch. The default of `session`
  is Claude Code's.
- **Rule that is costly to break**: the settings are those of main's last commit, so no session can change the gate that
  its work must pass. To read them starts no process, since the board looks each second. One monitor that cannot be read
  hides none of the others.
- **Limit**: the keys, their defaults and the words of each error stay. So does what `internal/board` shows.
- **Limit**: a fix for a test in `internal/board` may go on at the same time. `job` moves next, so leave its rules
  alone.
- **Limit**: the row for `settings` in `ARCHITECTURE.md` is brought up to date with the work.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
