# Spec 25: The daemon runs a project as the developer's terminal does

Status: Proposed

## Overview

`kiln monitor install` writes a launchd job that keeps `kiln monitor daemon` running. The job passes on the `PATH` and
`TMPDIR` of the command that installed it, and nothing else of the developer's environment. So a developer who sets a
toolchain's variable in their shell's profile has two environments. A command they run in a terminal, such as `kiln
fire` or `kiln monitor run inspect`, runs each gate and session with the variable. The daemon runs each monitor's check,
gauge, gate and session without it. A monitor can then find a problem that the developer's terminal never shows, and
`kiln doctor` says nothing of it.

What showed the need, in odh from 2026-12-06 to 2026-12-08:

- The developer's `~/.zshenv` exports `GOPATH`, `GOBIN` and `GOTOOLCHAIN=local`. No file of `go env -w` holds them. In a
  terminal, `go env GOPATH` prints `~/.local/share/go`. With only the job's `PATH` and `TMPDIR`, it prints `~/go`, so
  the daemon keeps a second module cache there.
- Under the daemon, the gauge of odh's `inspect` monitor read one finding more than it reads in a terminal: `Possibly
  unused dependency (VgoUnusedDependency)`, on `golang.org/x/tools` in `go.mod`.
- The gauge ran three times in a fresh clone of odh at `adb7a17`. It printed that finding with only the job's `PATH` and
  `TMPDIR`. It did not print it with `GOPATH` added, or with the developer's whole environment. Both module caches hold
  `golang.org/x/tools@v0.53.0`, and why GoLand flags the module under the other `GOPATH` is not known.
- The fix of 2026-12-06, build `inbh54zz4s5i`, left the finding and landed, since a fix's gate reads the gauge only over
  the files the fix changed. The fix of 2026-12-07, build `ahnsaf5nvdz7`, asked for the developer. It called the finding
  a false positive, and proposed a line in the monitor's `lib/kept` to hide it. Its ten other repairs went with the ask.
- `kiln doctor` in odh printed `found no problem`.
- The job has no `GOTOOLCHAIN` either, so Go may fetch a toolchain there, which the developer's terminal forbids.

A profile that sets `GOPRIVATE`, `GOPROXY` or `GOFLAGS` would fare worse: the daemon's gate would fail where the same
gate passes in a terminal. No run has shown that yet.

`NOTES.md` holds an open decision with the same cause: how an unattended session signs in under launchd, since the job
carries no `CLAUDE_CODE_OAUTH_TOKEN`.

## Goals

- A check, gauge, gate or session that the daemon runs reads the toolchain's settings that the developer's terminal has.
- Where the daemon's environment still differs from the terminal's, `kiln doctor` says so, before a monitor acts on the
  difference.

## Non-goals

- A change to which variables a gate's command or a session inherits from kiln, which `internal/proc/env.go` decides.
- A repair of odh's `inspect` monitor, or of GoLand's inspection.

## Open Questions

1. Where the daemon's environment comes from. The job could start the daemon through the developer's login shell, which
   reads their profile at each start. `kiln monitor install` could record more variables, which `kiln.json` or the
   preset names. Or it could record the whole environment of the command that installed it.
2. Whether a secret in the developer's profile may reach a session. `proc.Child.Env` passes kiln's environment to each
   gate's command and each session, less the few names it withholds. `docs/reference.md` tells the developer that the
   job passes only `PATH` and `TMPDIR`, and to keep a secret in a file.
3. Whether a value recorded at install may go stale. Today's `PATH` does: an edit to the profile reaches the daemon only
   when the developer installs again.
4. How `kiln doctor` finds a difference without knowing the toolchain. It could run each command of
   `writablePathCommands` under the job's environment and under its own, and compare what each prints. In odh, `go env
   GOCACHE GOMODCACHE` would differ. Doctor runs no such command today.
5. Whether the answer to question 1 settles the sign-in decision in `NOTES.md`, or leaves it open.

## Acceptance tests

### 1. A monitor the daemon runs reads a variable of the developer's terminal

- **Given**: a terminal whose environment sets a variable that launchd gives no job, and a monitor whose check prints
  that variable in its summary.
- **When**: the developer runs `kiln monitor install` in that terminal, and the job it wrote runs the monitor.
- **Then**: `kiln status` shows the terminal's value of the variable in the monitor's summary.

### 2. kiln doctor names a difference between the two environments

- **Given**: a checkout whose launchd job lacks a variable the developer's terminal has, where a command of
  `writablePathCommands` prints a path that depends on it.
- **When**: the developer runs `kiln doctor` in that terminal.
- **Then**: `kiln doctor` reports that the daemon's environment differs from the terminal's, and names what differs.

## Technical Plan

- `jobEnv`, in `internal/kiln/monitor_install.go`, names the variables the job keeps: `PATH` and `TMPDIR`. `launchdJob`
  writes them into the job's `EnvironmentVariables`, and `TestLaunchdJobEnv` holds that.
- `uat/testdata/monitors/install-keeps-the-daemon.txtar` reads the job with `plutil`, and starts no launchd.
- `Doctor`, in `internal/kiln/doctor.go`, already notes a checkout with monitors that no launchd job runs.
- `docs/reference.md` says the job passes on only `PATH` and `TMPDIR`. That sentence changes with the code.
- Spec 21, `linux`, plans a systemd unit with `Environment=PATH=<PATH> TMPDIR=<TMPDIR>`. Whichever of the two specs
  builds second follows the first.
- The proof outside the tests: after `kiln monitor install` runs again in odh, the `inspect` monitor's gauge reads no
  finding in `go.mod` under the daemon. Until then odh's developer sets no `GOPATH` with `go env -w`, which would hide
  the fault.
- The rest waits on the Open Questions, and on a session that shapes this spec.

## Alternatives Considered

### Each developer sets the variable where launchd's job reads it

- **Pros**: No change to kiln. `go env -w GOPATH=...` writes Go's own file, which every process reads.
- **Cons**: Each developer learns of it from a wrong finding or a failed gate. Each toolchain has its own such file, and
  some have none.
- **Reason for Rejection**: The guide prefers a design that makes the mistake impossible to a rule against it.

### odh keeps the finding in its monitor's kept list

- **Pros**: It ends odh's stop with one line.
- **Cons**: It hides one finding of one project. The daemon still runs odh with another `GOPATH`, and the next
  difference shows as another wrong finding.
- **Reason for Rejection**: It treats the symptom, and the fix's agent proposed it only because nothing told it the
  environments differ.
