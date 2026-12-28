# What kiln keeps on disk has a package of its own

## Goals

- Someone who has never read the code finds in `internal/book` all that kiln keeps in `.git/kiln`: the book of jobs and
  monitors, the log, and the locks. Today that stands in `book.go` and `repo.go` of `internal/kiln`.
- They find there which locks there are, what each guards, and which is taken before which. Today the names of the lock
  files are spread over five files, and nothing tells their order.
- `landing`, which moves next, can read and change the book, log a gate and take its locks without calling back into
  `internal/kiln`.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone looks for what kiln keeps

- **Given**: a reader who wants to know what becomes of a change to the book when kiln is killed in the middle of it, or
  what a second `kiln accept` waits for.
- **When**: they look at the folders in `internal/`, and run `go doc ./internal/book`.
- **Then**: they find both, on about one screen. The names of files, how they are written and how a lock is held stay
  inside.

### 3. Someone takes a lock

- **Given**: `internal/kiln` after this work.
- **When**: someone searches it for the name of a lock file, or for `Flock`.
- **Then**: there is none. A caller names what it is about to do, such as the landing of a job, and the package knows
  the file.

### 4. Someone takes a shortcut

- **Given**: a change that has `internal/book` import another package of kiln's than `job`.
- **When**: the checks of a commit run, and those of the gate.
- **Then**: they fail, and say which import is not allowed, and why, as for `internal/git` in `.golangci.yml`.

## Constraints

- **Decision**: `book` keeps things and decides nothing. What becomes of a job is `job`'s, and when a monitor is due is
  `internal/kiln`'s. What is news to whoever waits for a job stays there too. An event of the log and how jobs ended
  belong to the book.
- **Decision**: the interface is small. Look first at what `finish.go`, `land.go` and `guard.go` need, since these move
  next, then at the rest. Export what they call, and nothing for later.
- **Decision**: a job comes into the book and leaves it by a method, so that its lines always reach the log.
- **Decision**: write down the order of the locks as you find it in the code, with what would go wrong in another order.
  If two places take the same two locks in different orders, that is a bug to file, and not one to fix here.
- **Rule that is costly to break**: one change of the book is all or nothing. It is made under one lock, on what the
  disk holds by then. The log is written before the book, and the book is on disk before it takes the place of the old
  one.
- **Rule that is costly to break**: a lock ends with the process that holds it. One that a kiln may hold for an hour
  says what that kiln does, and a caller that waits for it is told so.
- **Rule that is costly to break**: the board looks each second. It reads only what is new in the log.
- **Limit**: the words and the form of the log and of the book stay, and so do the names of all files. A kiln of before
  may still run.
- **Limit**: the row for `book` in `ARCHITECTURE.md` is brought up to date with the work.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
