# launchd has a package of its own

## Goals

- Someone who has never read the code finds in `internal/launchd` how macOS comes to run kiln by itself. Today that
  stands in `internal/kiln/schedule.go`, between what turns monitors on and off.
- The package needs nothing of kiln's. Today it reads and writes kiln's book to learn whether a tick began.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone looks for how kiln runs by itself

- **Given**: a reader who wants to know what kiln leaves on a Mac once monitors are on, and what takes that away.
- **When**: they look at the folders in `internal/`, and run `go doc ./internal/launchd`.
- **Then**: they find both, on less than a screen. The form of launchd's file, its commands and how long kiln waits for
  it stay inside.

### 3. Someone reads how a monitor is turned on

- **Given**: `On` and `Off` in `internal/kiln`.
- **When**: someone reads them.
- **Then**: they meet the book, the lock and the order of the steps, and nothing of how launchd is spoken to.

### 4. Someone takes a shortcut

- **Given**: a change that has `internal/launchd` import another package of kiln's.
- **When**: the checks of a commit run, and those of the gate.
- **Then**: they fail, and say which import is not allowed, and why, as for `internal/git` in `.golangci.yml`.

## Constraints

- **Decision**: `launchd` knows no monitor, book or tick. Its caller says what to run, where and how often, and gives it
  a way to ask whether that began. `Ticks` stays in the book, and `On`, `Off` and their lock stay in `internal/kiln`.
- **Decision**: the words for the developer are kiln's, such as that monitors look by themselves only on macOS.
  `launchd` returns what happened and what was printed. `tail` moves to `internal/plain` in `shell-package`, so leave it
  where it is, and shorten the text in `internal/kiln`.
- **Rule that is costly to break**: the order of the steps. On the way in, launchd lets go of the old job before the
  file changes, a tick under way is left alone where nothing changed, and nothing is left where none begins. On the way
  out, the file goes first, or launchd would take it up again at the next login.
- **Limit**: the label, the file's place and its content stay as they are, since Macs hold them already.
- **Limit**: no test changes what launchd runs on this Mac.
- **Limit**: two other jobs work in `internal/kiln` at the same time: `git-rebase`, `shell-package` and
  `launchd-package` go side by side. Keep to your part, so that the three hardly meet. Where `ARCHITECTURE.md` or
  `.golangci.yml` conflicts, keep what each of them added.
- **Limit**: what `ARCHITECTURE.md` says of `launchd` is brought up to date with the work, in both tables.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
