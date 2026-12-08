# Spec 25: The daemon runs a project as the developer's terminal does

Status: Approved, 2026-12-08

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

What a shape session measured on the developer's Mac, on 2026-12-08:

- launchd gives a job `HOME`, `USER`, `LOGNAME`, `SHELL` and the `PATH` `/usr/bin:/bin:/usr/sbin:/sbin`. The
  daemon that runs in odh holds those, and the job's `PATH` and `TMPDIR`.
- From that environment, `/bin/zsh -l -c env` took 0.2 seconds. It printed `GOPATH`, `GOBIN`, `GOTOOLCHAIN` and the
  terminal's `PATH`, and `go env GOPATH` printed `~/.local/share/go` under it.
- The developer's `~/.zshenv` exports `TMPDIR` only while a disk image is mounted. The job holds the value of the day
  it was installed, mounted or not.
- An interactive shell, `/bin/zsh -l -i -c env`, also printed what `~/.zshrc` exports. With no terminal, it printed
  `can't change option: zle` twice.
- kiln already starts each command of `writablePathCommands` from the developer's shell, as `inSession` in
  `internal/kiln/shell.go` does. So under the daemon, a session in odh may write Go's module cache under the
  terminal's `GOPATH`, while the gate and the gauge beside it use `~/go`.

A profile that sets `GOPRIVATE`, `GOPROXY` or `GOFLAGS` would fare worse: the daemon's gate would fail where the same
gate passes in a terminal. No run has shown that yet.

`NOTES.md` holds an open decision with the same cause: how an unattended session signs in under launchd, since the job
carries no `CLAUDE_CODE_OAUTH_TOKEN`.

## Goals

- A check, gauge, gate or session that the daemon runs reads the toolchain's settings that the developer's terminal has.
- An edit to the developer's profile reaches the daemon's next look, with no `kiln monitor install`.
- No file holds a value of the developer's environment, so none holds a secret the profile exports.
- When the developer runs `kiln doctor`, it names each program of `kiln.json` that the daemon finds at another path
  than the terminal does, and each writable path that differs between the two.
- While the daemon cannot read the shell's environment, `kiln status` shows each due monitor skipped, and why.

## Non-goals

- A change to which variables a gate's command or a session inherits from kiln, which `internal/proc/env.go` decides.
- A repair of odh's `inspect` monitor, or of GoLand's inspection.
- What an interactive shell alone sets, such as an export in `~/.zshrc`. A shell with no terminal runs such a file's
  prompt and key bindings too, and may wait for a key.
- A difference that `kiln doctor`'s two comparisons miss: a variable that moves no program `kiln.json` runs and no
  path a command of `writablePathCommands` prints. A `GOFLAGS` or a `GOPRIVATE` that only `~/.zshrc` exports is one.
  When: a monitor acts on such a difference.
- `kiln fire`, and a `kiln monitor run` the developer types. Each has the terminal's environment already.

## Open Questions

<!-- Keep each question here, across sessions, until it is answered. Then move the answer to where it belongs. -->

## Acceptance tests

### 1. A monitor the daemon runs reads a variable the developer's login shell exports

- **Given**: a developer whose login shell exports a variable, and a monitor whose check prints that variable in its
  summary.
- **When**: `kiln monitor daemon` starts in an environment without the variable, as launchd starts it, and runs the
  monitor.
- **Then**: `kiln status` shows the shell's value of the variable in the monitor's summary.

### 2. kiln doctor names a difference between the two environments

- **Given**: a checkout with a monitor, and a terminal that sets a variable the developer's login shell does not export.
  A command of `writablePathCommands` prints a path that depends on the variable.
- **When**: the developer runs `kiln doctor` in that terminal.
- **Then**: `kiln doctor` notes that the daemon's environment differs from the terminal's. The note names the command,
  and the path it prints in each.

### 3. A login shell that fails runs no monitor, and kiln says why

- **Given**: a developer whose login shell exits with an error as it starts, and a monitor that is due.
- **When**: `kiln monitor daemon` looks, and the developer then runs `kiln status` and `kiln doctor`.
- **Then**: the monitor's check has not run. `kiln status` shows the monitor skipped, and why. `kiln doctor` reports
  as a problem that the daemon cannot read the shell's environment, with what the shell printed.

## Technical Plan

### The read

- The look reads the environment of the developer's login shell. `MonitorDaemon`, in
  `internal/kiln/monitor_daemon.go`, starts each look, one `kiln monitor run`, with the variable `KILN_DAEMON` set in
  the look's environment. Nothing else sets it, and a test sets `KILN_NOW` the same way. A daemon the developer
  starts by hand sets it too.
- With that variable, `MonitorRun`, in `internal/kiln/monitor_run.go`, makes the read once it holds the monitors'
  lane, and before `recover`. So one process holds the lane, makes the read, and writes what follows from it.
- One func picks the shell, for the read and for `projectShell.inSession` in `internal/kiln/shell.go`, by the rule
  `inSession` holds today: the shell `SHELL` names when it is zsh or bash, and `/bin/zsh` otherwise. Both shells take
  `-l -c`. Another shell, such as tcsh, does not.
- The shell gets `-l -c` and a command that prints the shell's whole environment, as `env -0` prints it. zsh then
  reads `.zshenv`, `.zprofile` and `.zlogin`. bash reads `.bash_profile`, or `.profile` without one.
- The shell starts from the look's environment. So a variable that only the daemon has, such as `KILN_NOW` in a
  test, stays, and a variable the shell exports replaces the daemon's.
- What the read printed becomes the look's environment, `Repo.env`. Each check, gauge, gate and session of the look
  inherits it, by the rules of `proc.Child.Env`, which do not change.
- Trap: two places in `internal/kiln` read the process's environment, not `Repo.env`. `gate.go` looks `git` up on
  `os.Environ()`, and `online`, in `online.go`, takes its proxy from `http.ProxyFromEnvironment`. The build aims
  both at `Repo.env`, so a proxy the profile exports reaches the look's request.
- A startup file may print to standard output. The command prints a marker before the environment, and the read takes
  only what follows the marker.
- The read fails when the shell exits with an error, prints no marker, or runs past 30 seconds. kiln then kills the
  shell's process group, as `projectShell.run` kills a command's. The 30 seconds are the read's own, as
  `notifyShell` in `internal/kiln/notify.go` has its own. `kiln.json`'s `"timeout"` does not change them.
- The read fails too when the `PATH` it printed holds no `claude`. A fix could start no session there.
- The look never falls back to the daemon's environment. A look under launchd's bare environment is the fault this
  spec ends.

### A read that fails

- The look skips each monitor that is due, as it skips one with no connection to Claude's API. `monitorRunning.skipped`,
  in `internal/kiln/monitor_run.go`, writes that monitor line, found `skipped`, with the host kiln asked. A skip for
  the shell writes the same line, with why the read failed in place of the host.
- The look then ends. It runs no `recover`, so no landing and no gauge runs under the daemon's bare environment.
- Unlike a skip with no connection, it skips a due monitor with no `agent.md` too, since its check would run under
  the wrong environment.
- A skip is no run, so the monitor stays due, and the next hour's look reads the shell again.
- The look prints `<name>: skipped: ` and why, with the last line the shell printed, as it prints
  `<name>: skipped: no connection to <host>` today.
- `kiln status` shows a skip with no connection as `skipped <time> with no connection`, by `standing.when` in
  `internal/kiln/monitor_show.go`. For the shell it shows `skipped <time>`, then a reason that holds `login shell`.
  `kiln tui` words a skip itself, in `internal/tui/draw.go`, and gets the same reason.
- The doc of the ledger's monitor line, in `internal/kiln/ledger.go` and `internal/kiln/kiln.go`, names the second
  cause of a skip.

### The job

- `jobEnv`, in `internal/kiln/monitor_install.go`, goes, with the job's `EnvironmentVariables` and
  `TestLaunchdJobEnv`. launchd gives the job `HOME` and `SHELL`, which is all the read needs.
- `uat/testdata/monitors/install-keeps-the-daemon.txtar` reads no key that changes.
- Spec 21, `linux`, moves `MonitorInstall` and launchd's job to `monitor_install_darwin.go`, and
  `TestLaunchdJobEnv` to a test file of macOS's own. It also changes the shell `inSession` falls back to. Whichever
  of the two specs builds second follows the first: this one deletes `jobEnv` and that test where they then are, and
  the read falls back as `inSession` then does.

### kiln doctor

- `diagnoseTools`, in `internal/kiln/doctor.go`, runs only with a monitor in the working tree, as its note on the
  daemon does today. It makes the read once, from the environment launchd gives a job: doctor's own `HOME`, `USER`,
  `LOGNAME` and `SHELL`, and the `PATH` `/usr/bin:/bin:/usr/sbin:/sbin`.
- A read that fails is a problem, by each rule the look fails it by, a `PATH` with no `claude` included. Its line
  names the shell, and holds the last line the shell printed, or that no `claude` is on the shell's `PATH`.
- Doctor then compares what the read printed with doctor's own environment, in two ways. Each difference is a note,
  which is no problem, since the developer may have set a variable in one terminal on purpose.
- Programs: `claude`, and the first word of each command of `kiln.json` that holds no slash, as `config.commands`
  and `firstWord` in `doctor.go` read them. Doctor looks each up on both `PATH`s, with `proc.Look`. A program found
  at two paths, or on one `PATH` alone, gets a note that names the program and both findings.
- Paths: doctor runs each command of `writablePathCommands` twice, with `sh -c` alone, once in each environment. It
  does not start `sh` from the developer's shell, as `inSession` does, since that shell would export the same
  variables to both. Where the two print different words, or one alone fails, the note names the command and what
  it printed in each.
- Each note holds `kiln monitor daemon`, and gives the daemon's finding before the terminal's. It ends with the fix:
  export the variable in a file the login shell reads.
- A terminal without `claude` stays a problem, as today.
- Doctor runs each such command through `config.shell`, so `kiln.json`'s `"timeout"` bounds it.
- Doctor's doc says today that Doctor calls no network and writes nothing. The doc names the shell and the commands
  doctor now runs, and says that a command run in the daemon's environment may reach the network there, as the
  daemon's own run of it would. A `go env` without the terminal's `GOTOOLCHAIN=local` may fetch a toolchain.

### Tests

- Trap: on macOS a login shell runs `/etc/zprofile` or `/etc/profile`, whose `path_helper` moves `/usr/local/bin` and
  the system's other directories to the front of `PATH`. In a test, a real `claude` there would then come before the
  scripted one.
- Trap: a test's `HOME` is its own, but the developer's `ZDOTDIR` would aim zsh at their real startup files.
- So `hometest.Seed`, which fills the `HOME` of each test and of each script of `internal/scenariotest`, also writes
  `.zprofile` there. Its one line exports the test process's `PATH`, so the read ends with the `PATH` the test
  began with. `hometest.Main` and `scenariotest` set `SHELL=/bin/zsh` and drop `ZDOTDIR`. Each package doc says
  so.
- No test uses a stand-in for the shell. Each read in a test starts the real `/bin/zsh`.
- `scenariotest.Main` refuses today to run when the first `claude` on its `PATH` is not the scripted one. It also
  starts the login shell once, under a seeded `HOME`, and refuses unless the first `claude` on that shell's `PATH`
  is the scripted one. It asks the shell itself, and calls none of kiln's code for the read.
- With that seed, doctor's read and doctor's own environment find each program at one path. So these keep passing
  as they are: `uat/testdata/setup/doctor.txtar`, and `uat/testdata/monitors/daemon-runs-what-is-due.txtar`, which
  reads that doctor prints nothing of the daemon while one runs. A build changes neither.
- `TestDoctor` and `TestDoctorAddedConflict`, in `internal/kiln/doctor_test.go`, start a read they did not
  before. Their rows count the lines doctor prints, under a `PATH` of the test's own. The build gives each row a
  startup file that exports the row's `PATH`, so the two sides agree.
- `TestDaemonLooks` and the other tests of `monitor_daemon_test.go` give the daemon a look of their own, and start
  no shell.
- A test that needs more of the login shell adds lines after the seeded one. Test 1 adds an export. Test 3 adds a
  line that ends the shell with an error. Neither starts a session: each monitor's check prints `"fix": false`.
- Test 1 starts the daemon as `uat/testdata/monitors/daemon-runs-what-is-due.txtar` does, with the variable unset.
  It reads the summary as `uat/testdata/monitors/check-shown.txtar` does, in what `kiln status` prints.
- Test 2 sets its variable in the script's environment alone, and names in `writablePathCommands` a command that
  prints an absolute path built from the variable.
- Test 3 reads the skip in what `kiln status` prints, as `uat/testdata/monitors/offline-skip-runs-next.txtar` reads
  one with no connection. It reads doctor's problem on standard output, and doctor exits 1.

### Docs

- `docs/reference.md` says twice that the job passes on only `PATH` and `TMPDIR`, under the `notify` program and
  under "When a monitor runs". Both change: the daemon reads the login shell's environment before each look, so a
  `TMPDIR` belongs in the profile, and no `kiln monitor install` follows an edit.
- The sentence on a secret stays true in part: a secret the profile exports now reaches the `notify` program, each
  gate's command and each session the daemon runs, as it reaches those of `kiln fire`. The doc says so, and still
  tells the developer to keep a secret in a file.
- `docs/reference.md` and `kiln help monitors` say when kiln skips a due monitor. Each names the second cause.
- The doc of `MonitorInstall`, `kiln help daemon` and the doc of `Doctor` change with the code.
- In `internal/kiln/sandbox_test.go`, the comments of `TestWritableInSessionShell` and `sessionShellEnv` say a
  launchd job gives kiln `PATH` and `TMPDIR`, and none of the variables of `~/.zshenv`. Both change.
- `NOTES.md` drops its open decision on how a session signs in under launchd. A `CLAUDE_CODE_OAUTH_TOKEN` that the
  profile exports reaches the daemon's sessions, since `signIn` in `internal/proc/env.go` keeps it. `NOTES.md` gains
  a line under "Deferred until the need shows" for the Non-goal that names a When.

### Outside the tests

- After the build lands, the developer runs `kiln monitor install` again in kiln and in odh, which replaces each job
  with one that records no variable.
- The proof: odh's `inspect` monitor's gauge then reads no finding in `go.mod` under the daemon. Until then odh's
  developer sets no `GOPATH` with `go env -w`, which would hide the fault.

## Alternatives Considered

### kiln monitor install records the whole environment

- **Pros**: No shell starts under the daemon. The job holds exactly what the terminal had, an export of `~/.zshrc`
  included.
- **Cons**: The job is a file any user of the Mac can read, and it would hold each secret the terminal had. It would
  hold the terminal's own variables too, such as `TERM` and `SSH_AUTH_SOCK`. An edit to the profile reaches the daemon
  only when the developer installs again, as today's `PATH` does.
- **Reason for Rejection**: It writes secrets to a readable file, and it goes stale without a sign.

### kiln.json names the variables the job records

- **Pros**: The job holds only what the project asks for.
- **Cons**: Someone must learn which variables matter, for each toolchain, from a wrong finding or a failed gate. The
  values still go stale.
- **Reason for Rejection**: The guide prefers a design that makes the mistake impossible to a rule against it.

### The job starts the daemon from the login shell

- **Pros**: One line of the job, and no read in kiln.
- **Cons**: The shell runs once, as the daemon starts. An edit to the profile waits for the next login, and a
  `TMPDIR` that depends on a mounted volume keeps the value of that moment.
- **Reason for Rejection**: The read costs 0.2 seconds an hour, and nothing goes stale.

### An interactive shell

- **Pros**: It reads `~/.zshrc` too, where many developers export a `PATH`.
- **Cons**: With no terminal, such a file may print errors, start a terminal multiplexer, or wait for a key.
- **Reason for Rejection**: A daemon that hangs on a prompt runs no monitor. `kiln doctor` names what a login shell
  misses, with its fix.

### kiln doctor compares each variable of the two environments

- **Pros**: It would see every difference, a `GOFLAGS` or a `GOPRIVATE` included, and needs no key of `kiln.json`.
- **Cons**: A terminal has variables of its own that no profile exports. The session that shaped this spec held 41
  such names, among them `TERM`, `SSH_AUTH_SOCK` and four of Ghostty's, and Ghostty adds its own directory to
  `PATH`. Only four of the 41 came from `~/.zshrc`. Doctor would need a list of the names to leave out, which no
  compiler checks and each terminal app extends.
- **Reason for Rejection**: A note that prints on every run is not read. The two comparisons print nothing on the
  developer's Mac today, and name the differences that move a program or a cache.

### A stand-in for the shell in the tests

- **Pros**: No test would start `/bin/zsh`, and none would meet `path_helper`.
- **Cons**: A stand-in with no contract table against the real shell is a mock, which the guide forbids.
- **Reason for Rejection**: A seeded `.zprofile` keeps the scripted `claude` first, under the real shell.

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
