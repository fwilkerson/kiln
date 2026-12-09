# Spec 21: kiln on Linux

Status: Approved, 2026-12-08

## Overview

kiln runs on macOS alone. This spec makes its code build and its tests pass on Linux, and tests it there on each push.
kiln claims no support for Linux once this lands: the README still says macOS, and no release holds a Linux binary.
The developer asked for the port, as the commit that approved spec 20, `56ac77c`, records. On 2026-12-08 they set
its reach: baseline functionality, proved on GitHub's Linux runner, and more once they have a use for kiln on Linux.

What is macOS's own today, as a survey on 2026-12-05 found it, and a second on 2026-12-08 confirmed:

| Area            | Where                                           | What this spec does for Linux                   |
|-----------------|-------------------------------------------------|-------------------------------------------------|
| Process table   | `internal/proc/table.go`, `forks.go`, `tree.go` | `/proc` in place of `sysctl`, kqueue and `lsof` |
| Test harness    | `internal/scenariotest/await.go`                | the poll it has, where kqueue is absent         |
| Scheduler       | `internal/kiln/monitor_install.go`              | nothing: the command stays macOS's own          |
| Session sandbox | `internal/claude/settings.go`                   | nothing: Claude Code checks its own programs    |
| Session shell   | `internal/kiln/shell.go`                        | nothing: the Linux image holds `zsh`            |
| Opening a file  | `internal/kiln/view.go`                         | nothing                                         |
| git             | `internal/git/git.go`                           | nothing: with no `xcrun`, kiln keeps its git    |
| Shipped monitor | `internal/kiln/monitors/go/deps/lib/updates`    | a date 7 days back without BSD's `date -v`      |
| Tests           | `sed -i ''`, `Library/Caches`, `plutil`         | forms both systems run, or macOS's own test     |
| Delivery        | `.github/workflows/`                            | the Linux runner, in place of the macOS runner  |
| Docs            | `CLAUDE.md`, package docs                       | what the code does on each system               |

- Two packages do not compile for Linux: `internal/proc` and `internal/scenariotest`, which both call kqueue.
  `GOOS=linux go build ./...` stops in `internal/proc`, so that build shows nothing of the packages that import it.
- `proc` finds an orphan of a session by its parent, process 1. On Linux an orphan goes to the nearest subreaper,
  which under systemd is the user's own manager, not process 1. A subreaper is a process that asked the kernel for
  the orphans of its descendants.
- Claude Code's sandbox on Linux needs `bubblewrap` and `socat`. Its check at startup looks for both on the PATH, and
  kiln sets `failIfUnavailable`, so without them no session starts.
- `sh tools/linux/run`, which `task linux` calls, runs a command in a Linux container that holds a copy of the
  checkout. It landed on 2026-12-08, before this spec, so the spec's numbers are measured. Its image holds Ubuntu
  24.04, git 2.56.1 and the Go that `go.mod` names. The image took 64 s to build, once, and a run starts in 4 s. On
  main's code, each package with a test fails to build there. A run from a build's worktree reads the repository's
  git directory, without kiln's records. A container ended within 5 s of a SIGKILL to its run.
- A sandboxed session ran `sh tools/linux/run`, since `kiln.json`'s `allowUnixSockets` lets it reach Docker. The
  session had the sandbox's settings as kiln writes them, but not kiln's deny rules or its auto mode.
- In a container that has no privileges, `bwrap --ro-bind / / true` exits 1, with "No permissions to create new
  namespace". In a container with privileges it exits 0, and `bwrap` mounts a new `/proc` and `/dev` there.
- No test starts a real session, so one ran before approval, on 2026-12-08: Claude Code 2.1.339 with Haiku, by the
  flags and the settings kiln writes, in a container with privileges on the developer's Mac. It showed:
    - The sandbox starts with `allowMachLookup` and `allowLocalBinding` set, which are macOS's keys. A command wrote
      in the checkout and nowhere else, and reached the allowed host and no other.
    - A sandboxed command opened a pseudo-terminal. On macOS it cannot, as
      `docs/research/tui/runs/2026-11-08-sandbox.md` measured.
    - Each command runs in a PID namespace of its own. An orphan of a command died when the command ended. While it
      lived, a process outside the sandbox read its working directory from `/proc`.
    - With no `bwrap` on the PATH, Claude Code refused to start, and named the install. In a container without
      privileges, the session started, and each command failed with the error of `bwrap`.
    - It did not cover a whole build by kiln, Ubuntu's AppArmor, or kiln's deny rules.
- Already portable: the cache directory, by `os.UserCacheDir`; `canonical` in `guard.go`, whose `/private` paths no
  Linux path matches; the ports kiln gives a session, all below Linux's ephemeral range; the sign-in, which kiln
  never reads; and the other four monitors kiln ships, whose scripts call nothing of BSD's alone.

## Goals

- kiln builds, and its tests pass, on Linux and on macOS. A test of one system's own code skips on the other.
- A build session runs the Linux tests of the code it writes, in a container on the developer's Mac, and the audit
  runs them again. No gate runs them: the developer runs `task linux` before `kiln accept`, and `ci.yml` runs them
  on each push.
- A session of a build or a fix is killed with every process it started, on Linux as on macOS.
- Each monitor kiln ships runs on Linux.
- On Linux, `kiln monitor install` sets up nothing, and says to run `kiln monitor daemon`.
- `ci.yml` tests each push on a Linux runner. `release.yml` tests there too, and builds macOS's binaries there.

## Non-goals

- Windows, and WSL 1.
- A claim that kiln supports Linux: the README's install steps, a Linux binary in a release, and a bash completion.
  When: the developer has a use for kiln on Linux.
- A job that keeps the daemon running on Linux, such as a systemd user unit. There the developer starts
  `kiln monitor daemon` under a supervisor of their own. When: the developer runs kiln's monitors on Linux.
- A `kiln doctor` that names a missing `bubblewrap` or `socat`, or a `bubblewrap` the system holds back. Claude Code
  refuses to start without the two, and names the install. When: a build on Linux stops for one of the three, and
  what kiln shows does not name the fix.
- `/bin/bash` where a session's shell falls back to `/bin/zsh`, and `xdg-open` where `kiln tui` runs `open`. When:
  the developer has a use for kiln on Linux.
- A macOS runner. The developer runs macOS's tests on their Mac, at each commit to main. GitHub's macOS runner is
  slow to acquire, and slow to run.
- A session inside a container without privileges. kiln does not set `enableWeakerNestedSandbox`, which weakens the
  sandbox.

## Open Questions

None.

## Acceptance tests

### 1. kiln builds for Linux

- **Given**: kiln's repository.
- **When**: kiln is built for Linux.
- **Then**: the build makes a kiln.

### 2. A session's orphan is killed on Linux

- **Given**: on Linux, a build whose session starts a process in the build's checkout. The process outlives the shell
  that started it, and leaves that shell's process group.
- **When**: the session ends.
- **Then**: the process no longer runs.

### 3. kiln monitor install sets up nothing on Linux

- **Given**: a repository, on Linux.
- **When**: the developer runs `kiln monitor install`.
- **Then**: it fails, and says to run `kiln monitor daemon`. It writes no job.

## Technical Plan

### Tests by system

- A scenario that holds one system's own behavior starts with testscript's condition for it: `[!linux] skip`, or
  `[!darwin] skip`. testscript knows both, so no variable names the system. A Go test of such code sits in a file
  named `_linux_test.go` or `_darwin_test.go`.
- `arch_test.go` lists each scenario that holds a condition on the system, on any line, and each test file that one
  system alone compiles, by its name or its build constraint. It fails for one the list does not hold. So a build
  that moves a check to one system changes that list, where the audit reads it. The list starts with
  `uat/testdata/monitors/install-keeps-the-daemon.txtar`, which reads launchd's job with `plutil`;
  `uat/testdata/build/verify-never-reads-the-build.txtar`, for its two lines; `internal/proc/facts_darwin_test.go`;
  and tests 2 and 3.
- Tests 2 and 3 are Linux's own, so the gate on the Mac skips them. kiln's proof needs one test that fails on main's
  code there, and test 1 does.
- The developer chose to keep Linux out of the gate, so no gate holds a build to tests 2 and 3. Four runs do, each
  with `sh tools/linux/run`: the build session's, the audit's, the developer's before `kiln accept`, and `ci.yml`'s
  on each push.
- The verify session cannot run tests 2 and 3, since main's code does not compile for Linux. It writes them from the
  forms below. It changes nothing in `internal/scenariotest`: the build ports it, and adds `subreaper` there.

### The Linux container

- `sh tools/linux/run <command>` exists on main, and its header says what it does. With no command, it runs each
  command of the gate. `task linux` calls it. The build adds to `tools/linux/Dockerfile` each program a test turns
  out to need there, and changes nothing else of the two.
- The approval's commit adds one rule to "How this project checks its work" in `.kiln/agents/build.md`: run the
  tests of code that is Linux's own with `sh tools/linux/run go test <package>`, before the turn ends. It adds a rule
  to `.kiln/agents/audit.md` too: run those tests the same way, and report one that fails as a finding. Neither
  rule names this spec, so each holds for a later build. A session changes neither file.
- Where Docker does not answer in a session, the session says so in its last reply, and the developer's run of
  `task linux` is the first.
- Test 1's script runs `go build -o "$WORK/kiln" ./cmd/kiln` in `$KILN_REPO` twice: with `GOOS=linux GOARCH=amd64`,
  and with `GOOS=linux GOARCH=arm64`. It checks that each wrote the file. The types of a system call differ by
  architecture: the Mac's container is `arm64`, and GitHub's runner is `amd64`.

### The process table

- `internal/proc` splits by file name. `table_darwin.go` and `forks_darwin.go` hold today's code.
- `table_linux.go` reads `/proc`: a process's parent, group, state and start from `/proc/<pid>/stat`, its real user
  from `/proc/<pid>/status`, and its working directory from the link `/proc/<pid>/cwd`. It runs no `lsof`.
- Trap: the second field of `stat` is the program's name, which may hold spaces and parentheses. Read the fields
  after the last `)`.
- Trap: a process may exit between the read of `/proc` and the read of its `stat`. `list` leaves that process out.
  It answers an error only when it cannot read `/proc` itself, since `tree.look` kills nothing after an error.
- `Process.Born` keeps its rule on both systems: it orders two processes by their start, and differs for a reused
  pid. On Linux it comes from the start in clock ticks since boot. Its doc says so.
- `lsofLimit` is macOS's own. Its row of `TestFacts` moves to `facts_darwin_test.go`, and the package doc keeps its
  sentence, for macOS.
- `forks_linux.go` watches no fork, since Linux has no kqueue: its `wait` sleeps for `treePoll`.
- On Linux, `RunSession` starts a session's program under a parent of its own, the keeper. The keeper is the running
  binary, started again: `proc` knows at its init, by a variable in the environment, that it is one. It makes itself a
  subreaper, with `prctl(PR_SET_CHILD_SUBREAPER)`, and starts the program with the standard streams it was given.
- An orphan of the session then becomes the keeper's child, under systemd, in a container or in a terminal alike. So
  the tree finds it by its parent, as it finds any process. Linux needs no orphan rule: `tree.adopt` and
  `workingDirs` stay macOS's own.
- The keeper waits on every child, with `wait4(-1)`, so an orphan that exits leaves no zombie. Once the program has
  exited, the keeper kills each child that remains, until none does. Then it exits as the program did: with its
  status, or by its signal.
- Trap: the keeper takes its variable out of the environment before it starts the program. Otherwise each kiln the
  session starts, such as `kiln hook`, would become a keeper.
- kiln itself is never a subreaper, and reaps no child but its own. A process-wide subreaper would adopt the orphans
  of every other test of a test binary, and a reaper there would take the exit status that `os/exec` waits for.
- The sandbox's own PID namespace ends an orphan of a sandboxed command. The keeper is for the rest: a hook, an MCP
  server, and the scripted `claude` of a test, which run outside it.
- The package doc of `proc` says how each system reads the table and finds an orphan, in place of "kiln runs on macOS
  alone".
- Test 2's session runs two steps in its checkout. The first is
  `setsid sh -c 'echo $$ >"$WORK/orphan.pid"; exec sleep 600' >/dev/null 2>&1 &`. The second is
  `await "$WORK/orphan.pid"`, the harness's wait for a file, so the file exists before the session ends.
- Once `kiln fire` returns, however the build ended, the script reads `$WORK/orphan.pid`. It checks that `/proc`
  holds no such process, or holds it as a zombie, which `stat` shows as the state `Z`.
- The build adds one program to the harness, beside `await`: `subreaper <command>` makes itself a subreaper, runs the
  command, and exits as the command did. Test 2's script runs `subreaper kiln fire`. An orphan no keeper adopted then
  goes to `subreaper`, as it goes to the user's manager under systemd, and lives on. So test 2 fails for a kiln that
  looks for a session's orphans under process 1, which a container's first process would otherwise hide.

### The test harness

- `watchExit` in `internal/scenariotest/await.go` moves to `await_darwin.go`. On Linux, `watchExit` answers an
  error, so `waitExit` asks once a second whether the process still runs, as its doc says it does without kqueue.

### The scheduler

- `MonitorInstall` refuses on any system but macOS, before it writes a file or runs a program. Its error names
  `kiln monitor daemon`, so the command exits non-zero with that error on stderr, as test 3 reads it. launchd's job
  stays where it is, as plain Go that both systems compile.
- Test 3 checks too that `$HOME` holds no `Library/LaunchAgents`.

### The rest of the code

- `lib/updates` of the `go/deps` monitor finds the day 7 days back with `jq`, which it already requires.
  `uat/testdata/monitors/shipped-deps.txtar` holds its behavior on both systems.
- `internal/claude/settings.go` stays as it is: the sandbox started on Linux with each key it writes.

### Tests that name macOS

- Each `sed -i ''` in a test becomes one helper that edits a file, since GNU's `sed` reads `''` as a script. It
  is in `doctor_test.go`, `rules_test.go`, `init_test.go`, `monitor_add_test.go` and `agent_test.go` of
  `internal/kiln`. `uat/testdata/setup/doctor.txtar` runs it too, and so does the scripted session of
  `uat/testdata/build/guards-kiln-files.txtar`: each takes a form both systems run.
- The harness gives a script no cache directory today. The build adds `KILN_CACHE` to what the harness sets:
  kiln's directory under what `os.UserCacheDir` answers for the scenario's `HOME`.
  `uat/testdata/build/verify-never-reads-the-build.txtar` and `split-guards-sides.txtar` read it where they name
  `Library/Caches/kiln`.
- `verify-never-reads-the-build.txtar` also matches the folder Claude Code keeps a session's transcripts in, by
  `-Library-Caches-kiln-`: the path with a dash for each slash. That line becomes two, one under `[darwin]` and one
  under `[linux]`, each with its system's form, so neither system's check loosens.
- The tests that name `/bin/zsh` stay as they are, since the Linux image holds `zsh`.

### Delivery and docs

- `ci.yml` runs on `ubuntu-latest`, in place of `macos-latest`. Its one step after the checkout is
  `sh tools/linux/run`, so the runner and the developer's Mac test one Linux.
- `release.yml` runs on `ubuntu-latest` too. It runs `sh tools/linux/run`, then builds the two `darwin` archives as
  today, which Go compiles on Linux with `GOOS=darwin`. It builds no Linux archive. Each header says so.
- The docs say what the code does on each system, and none says kiln supports Linux. The package doc of `proc`
  says how each system reads the table. The doc of `MonitorInstall`, the topic of `kiln help` on the daemon in
  `internal/kiln/kiln.go`, and `docs/reference.md` say that the command is macOS's. The usage line of
  `kiln monitor install` stays, so `uat/testdata/setup/help.txtar` holds. `TestHelp` keeps
  `internal/kiln/help.txt` equal to the doc in `kiln.go`, and `go test ./internal/kiln -run TestHelp -write`
  writes it. `CLAUDE.md` says the code builds, and its tests pass, on Linux too.
- `README.md` keeps "kiln runs on macOS". Its line for `task linux` drops "kiln does not compile for Linux yet".

## Alternatives Considered

### kiln doctor names the sandbox's missing programs

- **Pros**: The developer would learn of a missing `bubblewrap` or `socat` before a build stops for it.
- **Cons**: Claude Code makes the same check when a session starts.
- **Reason for Rejection**: The developer chose the baseline alone, until they have a use for kiln on Linux.

### A systemd user unit in this spec

- **Pros**: `kiln monitor install` would keep the daemon running on Linux, as launchd's job does on macOS.
- **Cons**: No test can run a real systemd, so the unit's rules for a restart would land unrun. No one runs kiln's
  monitors on Linux yet.
- **Reason for Rejection**: The developer claims no Linux support yet, and the daemon runs by hand without it.

### The Linux tests in the gate

- **Pros**: The gate would hold each build, and each commit to main, to the tests of Linux's code.
- **Cons**: The gate would take about twice as long, and each commit would need Docker running.
- **Reason for Rejection**: The developer chose a command they run, `task linux`, over a slower gate.

### A variable that names the system a test is for

- **Pros**: One variable could pick the tests of a system on any machine.
- **Cons**: A test of Linux's code cannot run on macOS, whatever the variable says.
- **Reason for Rejection**: testscript's `[linux]` and `[darwin]` read the system the test runs on, with no setting.

### kiln as the subreaper

- **Pros**: One call in `RunSession`, and no second process for a session.
- **Cons**: The setting lasts for the life of the process. In a test binary, kiln would adopt the orphans of every
  other test, and its reaper would take exit statuses that `os/exec` waits for. A reviewer traced three such races.
- **Reason for Rejection**: A keeper for each session adopts that session's orphans alone.

### A cgroup for each session

- **Pros**: The kernel lists each process of a session, with no rule for orphans.
- **Cons**: kiln would need a cgroup systemd delegates to it, which a container or a plain terminal may not give.
- **Reason for Rejection**: A keeper needs no leave from the system, and works wherever kiln runs.
