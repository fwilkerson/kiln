# The project's commands run in a package of their own

## Goals

- Someone who has never read the code finds in `internal/shell` how kiln runs a command of the project, such as its gate
  or a monitor's check, and how it ends all that such a command started. Today that is `script` in `repo.go`, and
  `over.go`.
- `landing`, which moves later, can run the gate without calling back into `internal/kiln`.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass, and the tests changed only in names and in where they are. The report names each test that changed
  in another way, and why.

### 2. Someone looks for how the gate runs

- **Given**: a reader who wants to know what becomes of a dev server that the gate started, or of a gate whose kiln was
  killed.
- **When**: they look at the folders in `internal/`, and run `go doc ./internal/shell`.
- **Then**: they find both, on less than a screen. How processes are found and stopped, and how kiln notes which command
  runs, stays inside.

### 3. Someone takes a shortcut

- **Given**: a change that has `internal/shell` import another package of kiln's than `git`.
- **When**: the checks of a commit run, and those of the gate.
- **Then**: they fail, and say which import is not allowed, and why, as for `internal/git` in `.golangci.yml`.

## Constraints

- **Decision**: `shell` knows no job, gate, monitor or time limit. Its callers bring the folder, the command, where its
  output goes, and what to add to the environment. It takes from `git` which variables a hook sets.
- **Decision**: the command still does not learn which job it runs for. `shell` leaves out kiln's own variables, since
  each caller would otherwise have to remember that.
- **Decision**: `tail` moves to `internal/plain`. It shortens what any program printed, a session's screen included.
- **Decision**: `detach` stays. It starts kiln itself, and not a command of the project.
- **Rule that is costly to break**: the shell notes who it is before it becomes the command, so the note is there though
  kiln is killed. The name and the form of that file stay, since a kiln of before may have left one. Where kiln
  cuts a command off or was killed, everything that the command started ends with it, also in groups of their own, and
  never a program that only has the same number by now. As before this work, one in a group of its own is missed once
  the program that started it is gone, which `bugs/server-outlives-a-gate-cut-off.md` reports. What a command left
  behind as it ended by itself while its kiln ran, such as a dev server, runs on, also as before.
- **Limit**: two other jobs work in `internal/kiln` at the same time: `git-rebase`, `shell-package` and
  `launchd-package` go side by side. Keep to your part, so that the three hardly meet. Where `ARCHITECTURE.md` or
  `.golangci.yml` conflicts, keep what each of them added.
- **Limit**: the row for `shell` in `ARCHITECTURE.md` is brought up to date with the work.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
