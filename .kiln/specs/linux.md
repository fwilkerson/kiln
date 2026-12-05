# Spec 21: kiln on Linux

Status: Proposed

## Overview

kiln runs on macOS alone. This spec makes it run on Linux, tests it there on each push, and releases a Linux binary.
It builds on `.kiln/specs/daemon.md`, kiln's own scheduler, which leaves the operating system one small job to hold.

What is macOS's own today, as a survey on 2026-12-05 found it:

| Area            | Where                                           | What Linux needs                                |
|-----------------|-------------------------------------------------|-------------------------------------------------|
| Process table   | `internal/proc/table.go`, `forks.go`, `tree.go` | `/proc` in place of `sysctl`, kqueue and `lsof` |
| Scheduler       | `internal/kiln/monitor_install.go`, `doctor.go` | a systemd user unit that keeps the daemon up    |
| Session sandbox | `internal/claude/settings.go`                   | `bubblewrap` and `socat`, which doctor checks   |
| Session shell   | `internal/kiln/shell.go`                        | `/bin/bash` where it falls back to `/bin/zsh`   |
| git             | `internal/git/git.go`                           | no call to `xcrun`                              |
| Shipped monitor | `internal/kiln/monitors/go/deps/lib/updates`    | a date 7 days back without BSD's `date -v`      |
| Tests           | `sed -i ''`, `/bin/zsh`, `Library/LaunchAgents` | forms both systems run                          |
| Delivery        | `.github/workflows/`, `README.md`               | a Linux runner, Linux binaries, install steps   |
| Docs            | `CLAUDE.md`, package docs, `docs/reference.md`  | each path and rule, for both systems            |

- The process table is the one part that does not compile: `GOOS=linux go build ./...` stops in `internal/proc`. The
  packages that import it were not compiled, so that build shows nothing of them.
- `proc` finds an orphan of a session by its parent, process 1. On Linux an orphan goes to the nearest subreaper,
  which under systemd is the user's own manager, not process 1.
- Claude Code's sandbox on Linux needs `bubblewrap` and `socat`. kiln sets `failIfUnavailable`, so without them no
  session starts. Ubuntu's AppArmor keeps `bubblewrap` from making a user namespace until a profile or a sysctl
  allows it. `allowMachLookup` and `allowLocalBinding` are macOS's keys. Claude Code's docs say the second has no
  effect on Linux, and do not say what the first does there.
- "No sandboxed session can open a pseudo-terminal" was measured on macOS, in
  `docs/research/tui/runs/2026-11-08-sandbox.md`. No one has measured it on Linux.
- Already portable: the cache directory, by `os.UserCacheDir`; `canonical` in `guard.go`, whose `/private` paths no
  Linux path matches; the ports kiln gives a session, all below Linux's ephemeral range; and the sign-in, which kiln
  never reads.

## Goals

- kiln builds, and its tests pass, on Linux and on macOS.
- A session of a build or a fix is killed with every process it started, on Linux as on macOS.
- `kiln monitor install` keeps the daemon running on Linux, by a systemd user unit.
- `kiln doctor` names a missing `bubblewrap` or `socat` on Linux, with its fix.
- Each monitor kiln ships runs on Linux.
- `ci.yml` tests each push on a Linux runner. `release.yml` runs there too, and adds `kiln_linux_amd64.tar.gz` and
  `kiln_linux_arm64.tar.gz`.

## Non-goals

- Windows, and WSL 1.
- A bash completion. `_kiln` stays zsh's.
- A Linux with no systemd. There the developer starts `kiln monitor daemon` under a supervisor of their own.
- A macOS runner beside the Linux one. The gate on the developer's Mac tests macOS's code at each commit to main.

## Open Questions

1. How a build proves Linux's code before a push. Docker runs on the developer's Mac, so the gate could run the tests
   in a Linux container. Without it, GitHub's runner is the first Linux that runs the code.

## Acceptance tests

### 1. kiln builds for Linux

- **Given**: kiln's repository.
- **When**: kiln is built for Linux.
- **Then**: the build makes a kiln.

## Technical Plan

- `internal/proc` splits by build tag: `table_darwin.go` and `forks_darwin.go` hold today's code, and
  `table_linux.go` and `forks_linux.go` read `/proc`.
- The rest waits on Open Question 1, and on a session that shapes this spec after `daemon` lands.

## Alternatives Considered

### A systemd timer, with no daemon

- **Pros**: The closest thing Linux has to today's launchd job.
- **Cons**: A second scheduler whose rules no test reaches.
- **Reason for Rejection**: `.kiln/specs/daemon.md` moves the schedule into kiln.
