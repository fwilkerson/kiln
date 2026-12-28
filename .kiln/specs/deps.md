# One monitor keeps the Go modules, tools and GitHub Actions of a project up to date

## Overview

kiln ships `deps-go`, which raises the Go modules that a project requires. A project also depends on the version of Go
itself, on the tools in `mise.toml`, and on the GitHub Actions of its workflows, and nobody looks at those. On 28
December 2026, `deps-go` called jig healthy while its `go 1.27.2` had a vulnerability that jig's code reaches, and the
fix had been out for weeks.

## Goals

- One monitor, `deps`, finds what is out of date in `go.mod`, `mise.toml` and the workflows of GitHub Actions, and has
  it raised.
- A version has to be out for 7 days before it is taken, so that others meet a bad or hijacked release first.
- A known vulnerability that affects the project does not wait for that.
- A project that depends on more can add to it, and still gets what kiln improves in the rest.

## Non-goals

- Other kinds of dependencies, such as npm packages. A project adds a check of its own for them.
- Tools that a developer has for themselves, in mise's global config.
- A migration of projects that hold `deps-go`. There are two, and their coordinators change them by hand.
- Known vulnerabilities of GitHub Actions. An action always waits its 7 days.

## Acceptance tests

### 1. One job raises all that is due

- **Given**: a project where a module, the go line of `go.mod`, a tool in `mise.toml` and an action in a workflow each
  have a newer version that has been out for 7 days.
- **When**: the monitor looks.
- **Then**: one job starts, and raises all of them. What lands holds the newer versions, and all that has to change with
  them, such as mise's lock file. Its report names each with its old and its new version.

Where a project names one thing in two files, such as Go in `go.mod` and in `mise.toml`, both name the same version
afterwards.

### 2. Too young

- **Given**: a dependency whose newest version came out yesterday, and one before that, also newer than the project's, a
  month ago.
- **When**: the monitor looks.
- **Then**: it is raised to the one from a month ago. This holds too on a machine where mise has no such limit of its
  own.

### 3. A vulnerability that the code reaches

- **Given**: a Go project that calls code with a known vulnerability, in a module or in Go's own library, and whose fix
  came out yesterday.
- **When**: the monitor looks.
- **Then**: the job raises it to the lowest version with the fix, and the report names the vulnerability. Where a newer
  line of versions is due by age anyway, it is the lowest with the fix in that line, or the next look would raise it
  again.

### 4. A vulnerability that the code does not reach

- **Given**: a vulnerability in a module that the project requires, in code that it never calls.
- **When**: the monitor looks.
- **Then**: the module waits for its 7 days, like any other.

### 5. A tool with a vulnerability

- **Given**: a tool in `mise.toml` with a known vulnerability, and whose fix came out yesterday.
- **When**: the monitor looks.
- **Then**: it is raised to the lowest version with the fix, as in test 3.

### 6. An action keeps its form

- **Given**: an action that is pinned to a commit, with its version in a comment, and one that is named by a tag.
- **When**: both are raised.
- **Then**: the first has the commit of the new version, and that version in its comment. The second names the new tag.

### 7. A project that has only some of these

- **Given**: a project without `go.mod`, one without `mise.toml`, and one without workflows.
- **When**: the monitor looks.
- **Then**: it finds what there is, and calls nothing broken.

### 8. A look that cannot tell

- **Given**: no network, or a service that refuses to answer.
- **When**: the monitor looks.
- **Then**: the board calls the look broken, and not healthy, and says what could not be asked. This holds too where
  only one service fails, such as the one that mise asks.

### 9. A project adds its own

- **Given**: a project with a file of versions that kiln does not know, and a command that lists what is out of date
  there.
- **When**: it names that command in its copy of the monitor.
- **Then**: one job raises what both find. After an upgrade of kiln, the project has what is new in kiln's part, with no
  change to its copy.

### 10. A raise that breaks the project

- **Given**: two things to raise, one of which breaks the project.
- **When**: the job is at work.
- **Then**: it adapts the code, and where it cannot, it asks the developer. Neither is left out in silence.

### 11. The developer has one left out

- **Given**: a job that asked about a raise that breaks the project.
- **When**: the developer says to leave that one out.
- **Then**: the project notes the version that was left out, and why, in `.kiln/left-out.json`. The others land once the
  developer accepts the work with that note. The monitor finds it again once a newer version is due, or a vulnerability
  affects the project, and not before. Where the version that was left out fixes a vulnerability, an older one with the
  fix is due in its place. A session that leaves one out without being told to cannot land that unseen,
  since kiln cannot tell the two apart: any work with such a note waits for the accept.

## Constraints

- **Decision**: one job raises all that is due. The developer expects hardly any raise to hold up the rest, and one job
  costs fewer sessions and reviews.
- **Decision**: the check runs again on the work before it lands, as with other monitors. What comes due meanwhile is
  raised in the same job.
- **Decision**: Go goes to a new minor version too, such as from 1.27 to 1.28, once that has been out for 7 days.
- **Decision**: the check is a command of kiln, in Go and with tests. The developer wants no shell that loops or
  decides, and a project's copy of a monitor would else keep an old check.
- **Decision**: `deps` takes the place of `deps-go`, which goes, also in this project.
- **Decision**: of mise's files, the check reads `mise.toml` alone. What stands in `.config/mise/conf.d/` belongs to the
  tool that wrote it, such as jig, and an upgrade of that brings the new versions. Go there follows `go.mod`. So after a
  raise of Go the session has that tool write the file again, as `go tool jig init` does here, and does not edit it.
- **Decision**: a module that a `tool` line of `go.mod` names counts as one that the project requires itself, though
  `go.mod` marks it `// indirect`. `deps-go` passes over these, so jig was never raised here.
- **Decision**: the age of an action is that of its GitHub release, by the time at which GitHub published it. The date
  of a commit or a tag does not count, since its author sets it, and a hijacked action would run in CI with the
  project's secrets. An action without releases is not raised, and the README says so.
- **Decision**: the vulnerabilities of Go code come from govulncheck. The developer named it as the reason to upgrade
  within the 7 days.
- **Decision**: the check needs no program that the project does not use already. govulncheck is on this laptop only by
  the developer's own mise config.
- **Decision**: what ships names no project, and nothing of jig.
- **Fact**: `govulncheck ./...` exits with 3 where it finds something, but `govulncheck -json ./...` exits with 0 all
  the same. So the check goes by the findings in the JSON. That names the function that the code calls, or none where it
  does not call it. In jig it lists 8 vulnerabilities, all of Go itself, and Go 1.27.5 fixes each.
- **Fact**: `mise outdated --bump --json` lists only the tools that have a newer version, those of the global config
  included, each with the file that asks for it. It names the newest version that `minimum_release_age` allows, which is
  `7d` in the global config of this laptop.
- **Fact**: `mise audit --no-global --json` lists the known vulnerabilities of the tools, with the versions that fix
  them.
- **Fact**: neither exit status of mise tells that a look failed. Behind a dead proxy, `mise outdated` still exits with
  0, and prints cached answers or `{}`, with only a warning that it could not check some tools. `mise audit` exits with
  1 for a vulnerability, and also where it reached nobody, and then prints no JSON. Seen with mise 2026.12.12.
- **Fact**: `deps-go` asks how old the lowest newer version is. So a fresh patch of an old release can hold a module up
  for a week, which test 2 rules out.
- **Limit**: the build may try things with at most two real sessions.
