# git puts work on a newer main by itself

## Goals

- `internal/git` has a smaller interface. Its callers no longer put a landing together from `Straight`, `Pick` and
  `Squash`, which only `onto` in `internal/kiln/land.go` calls. One function does all of that: `Rebase`.
- Three names say what they give: `Sum` becomes `Fingerprint`, `Stamps` becomes `Authorship`, and `Holds` becomes
  `HasFolder`. Beside `MainHolds`, which is about files on main, `Holds` misled.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone follows a landing

- **Given**: `try` in `internal/kiln/land.go`.
- **When**: someone reads how the work gets on a newer main.
- **Then**: they meet one call to git for it, which returns the last commit there or the files that conflict. Whether
  the session's own commits go there or a single one, and why, is told in `internal/git`.

### 3. Someone reads the package

- **Given**: `go doc ./internal/git`.
- **When**: they look for how kiln puts commits on a newer main.
- **Then**: they find `Rebase`, and none of `Straight`, `Pick`, `Squash`, `Sum`, `Stamps` and `Holds`.

## Constraints

- **Decision**: git owns the choice between the session's own commits and a single one, since it goes by what git makes
  of them. kiln owns what it knows of a job: which commits landed already, and the message for a commit that has no
  other. It passes these in.
- **Rule that is costly to break**: the result stays the same in each case. Work that stands there already stays as it
  is. The session's own commits go where they come to the same as one merge of all of its work. All goes in one commit
  where they do not.
- **Limit**: the report names what else in the interface could be smaller, and changes none of it. `landing` moves
  later, and makes most of the calls.
- **Limit**: two other jobs work in `internal/kiln` at the same time: `git-rebase`, `shell-package` and
  `launchd-package` go side by side. Keep to your part, so that the three hardly meet. Where `ARCHITECTURE.md` or
  `.golangci.yml` conflicts, keep what each of them added.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
