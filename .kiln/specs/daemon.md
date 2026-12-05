# Spec 20: kiln schedules its own monitors

Status: Approved, 2026-12-05

## Overview

Today launchd decides when a monitor runs. `kiln monitor install` writes a launchd job that starts `kiln monitor run`
once an hour, at the minute of the install. kiln then runs each monitor whose `hours` have passed. The developer has no
say beyond `hours`: no way to turn a monitor off but to delete its directory, and no way to keep a monitor to the night.

Afterward a daemon of kiln's own, `kiln monitor daemon`, starts `kiln monitor run` each hour, on the hour. The
operating system only keeps that daemon running. The developer turns a monitor off and on with a command, and gives a
monitor the hours of the day in which it may start.

The need showed on 2026-12-05, when the developer asked for kiln on Linux. Linux has no launchd, so the schedule
would be written a second time, for systemd. No test of kiln's reaches either scheduler: today a test reads the text
of the launchd job, and none shows when the job fires. `.kiln/specs/linux.md` is the port, and builds on this spec.

## Goals

- `kiln monitor daemon` runs in a repository until it is stopped. It runs each monitor that is due, on, and inside
  a window, with no one at the keyboard.
- A monitor that falls due while the machine sleeps runs soon after the machine wakes.
- `kiln monitor install` sets up the job that keeps the daemon running, in place of the hourly job.
- The daemon's runs are the installed kiln's. A kiln installed over the daemon's own makes the next run. The daemon
  itself gives way to it too: it exits before its next look, and the job starts the installed kiln's daemon.
- `kiln monitor off <name>` keeps a monitor from running until `kiln monitor on <name>`. With no name, each command
  takes every monitor that main holds. Neither is a commit.
- A monitor's `monitor.json` names its windows, the hours of the day in which a run of it may start.
- `kiln status` and `kiln tui` say that a monitor is off, and say when a monitor outside its windows runs next.
- `kiln doctor` notes a repository with monitors and no daemon.

## Non-goals

- The Linux job that keeps the daemon running. `.kiln/specs/linux.md` adds it.
- A look more often than each hour. The rules of when a monitor is due were written for an hourly look, and stay as
  they are. "A look each minute", under Alternatives Considered, says what a faster look would break.
- A window finer than a whole hour, and a day of the week in a window.
- Ending a fix when its window closes. A window bounds when a run starts, and a fix that started runs to its end.
- One daemon for every repository. Each repository has its own, as each has its own launchd job today.
- A switch for a monitor that main does not hold yet. A monitor added while every other is off is on.
- `kiln monitor uninstall`. `kiln monitor off` stops every monitor, and `launchctl bootout` removes the job, as
  today.
- A run that starts when main moves, or when a monitor is turned on. `kiln monitor run <name>` runs one now.

## Open Questions

<!-- Keep each question here, across sessions, until it is answered. Then move the answer to where it belongs. -->

## Acceptance tests

### 1. The daemon runs what is due

- **Given**: a repository with two monitors. One is due, and one ran and is not yet due.
- **When**: `kiln monitor daemon` runs in the repository.
- **Then**: the due monitor runs, and the other does not. No one ran `kiln monitor run`.

### 2. One daemon for a repository

- **Given**: a repository in which `kiln monitor daemon` runs.
- **When**: the developer starts `kiln monitor daemon` there again.
- **Then**: the second says that a daemon already runs there, and waits. The first still runs.

### 3. A monitor that is off does not run

- **Given**: a repository with two due monitors, and `kiln monitor off` run for one of them.
- **When**: `kiln monitor daemon` runs in the repository.
- **Then**: the monitor that is on runs. The monitor that is off does not, and `kiln status` shows it off.

### 4. A monitor turned on runs again

- **Given**: a due monitor that was turned off, then on.
- **When**: `kiln monitor daemon` runs in the repository.
- **Then**: the monitor runs, and `kiln status` no longer shows it off.

### 5. Every monitor goes off at once

- **Given**: a repository with two due monitors.
- **When**: the developer runs `kiln monitor off` with no name, then `kiln monitor run`.
- **Then**: neither monitor runs, and `kiln status` shows both off.

### 6. Every monitor off but one

- **Given**: a repository with two due monitors, and `kiln monitor off` run with no name.
- **When**: the developer runs `kiln monitor on` for one of them, then `kiln monitor run`.
- **Then**: that monitor runs. The other does not, and `kiln status` shows it off.

### 7. A named run runs a monitor that is off

- **Given**: a monitor that is off.
- **When**: the developer runs `kiln monitor run` with the monitor's name.
- **Then**: the monitor runs, and `kiln status` still shows it off.

### 8. A monitor outside its windows waits

- **Given**: a due monitor whose `monitor.json` names a window, and a clock outside that window.
- **When**: `kiln monitor daemon` runs in the repository.
- **Then**: the monitor does not run. `kiln status` says it runs next when the window opens.

### 9. A monitor runs inside a window, and never after it closed

- **Given**: two due monitors whose `monitor.json` each names a window. The clock is inside one monitor's window, and
  after the close of the other's. The second ran before, and fell due while its window was open.
- **When**: `kiln monitor daemon` runs in the repository.
- **Then**: the first monitor runs, and the second does not.

### 10. kiln refuses a window it cannot read

- **Given**: a monitor whose `monitor.json` names a window that is no span of hours.
- **When**: the developer runs `kiln monitor run`.
- **Then**: kiln refuses that monitor, and says which window it could not read.

### 11. The job keeps the daemon running

- **Given**: a repository, on a Mac.
- **When**: the developer runs `kiln monitor install`.
- **Then**: the job launchd is given runs `kiln monitor daemon` in the repository. The job says to start it at
  login, and to start it again when it exits, while the repository's directory exists.

### 12. Doctor notes a repository with no daemon

- **Given**: a repository with a monitor, and no daemon.
- **When**: the developer runs `kiln doctor`, starts `kiln monitor daemon`, and runs `kiln doctor` again.
- **Then**: the first notes that no daemon runs the monitors. The second notes nothing of it.

## Technical Plan

### The daemon

- `kiln monitor daemon` is `(*Repo).MonitorDaemon`, in a new `internal/kiln/monitor_daemon.go`. It takes no
  argument, and runs in the foreground until SIGINT or SIGTERM. A signal reaches the look in progress too, which ends
  as a `kiln monitor run` the developer interrupts does.
- A look is one `kiln monitor run` with no name, which the daemon starts as a child, by the path `os.Executable`
  gave it. It is the path the launchd job names. So each look runs the kiln installed there, and the daemon itself
  holds no rule of when a monitor is due. The daemon prints what the look prints.
- The daemon looks once when it starts. Then, each minute, it reads the clock. When the clock's hour is not the hour
  its last look began in, it looks again. One look ends before the next begins.
- Go's timers do not count the time a machine sleeps. So the minute's timer fires soon after a wake, the hour has
  changed, and the daemon looks. No code reads a wake event.
- `$KILN_NOW` stands for the daemon's clock, as it does for `kiln monitor run`, and the look inherits it. A scenario
  sets it, so its daemon looks once, at its start.
- Before each look after its first, the daemon compares the file at its path to the file it started as. When the
  two differ, it looks no more. It prints `kiln monitor daemon: kiln changed at <path>, exiting so the job starts it`,
  frees the lock and exits 0. The job's `KeepAlive` starts the daemon again, which is the installed kiln's, and
  that daemon looks at its start. A daemon the developer started by hand exits the same way, and nothing starts it
  again: `kiln doctor` then notes that no daemon runs. The `synctest` test below holds the exit.
- A look that fails changes nothing in the daemon. `kiln monitor run` exits 1 while another kiln holds the monitors'
  lane, and during a reinstall. The daemon prints what it printed, and looks again at the next hour, as the hourly
  job does today.
- It holds `<git common dir>/kiln/daemon.lock`, which names it as `lockLane` in `internal/kiln/lane.go` names a
  lane's holder. A second daemon in any checkout of the repository prints
  `kiln monitor daemon already runs in this repository: waiting for it to exit`, and waits for the lock. It looks
  once it holds the lock. So a second launchd job, from a second checkout, costs one idle process and no restarts.
- A test with `testing/synctest` drives the loop: a look at the start, none within the hour, one when the hour
  changes, and one after a sleep. It holds that each look starts the program at the daemon's path anew.
- `slack` in `internal/kiln/hold.go` stays. Its doc names the daemon's look, within a minute after the hour, where
  it names launchd's tick.

### Off and on

- `kiln monitor off [<name>]` and `kiln monitor on [<name>]` write kiln's book through `store.update`. The book
  holds the name of each monitor that is off, and no switch for all. `crash.Step` marks the write, with a row in
  `flows` of `TestKilledAtEachStep`.
- With a name, each refuses a name that is no monitor at main's tip. With no name, `off` adds each monitor at main's
  tip, and `on` empties the list.
- `kiln monitor off x` prints `the monitor x is off, until kiln monitor on x`. `kiln monitor on x` prints
  `the monitor x is on`. With no name, each prints one such line for each monitor it changed.
- `kiln monitor run` with no name skips a monitor that is off, and writes no ledger line for it. So the daemon skips
  it too. `kiln monitor run <name>` runs it, as it skips a hold: the developer who names one is at the keyboard.
- A run reads the book each time it is about to start a check, a gauge or a fix of a monitor, in `pass` of
  `internal/kiln/monitor_run.go`. So a monitor turned off while a look runs starts nothing more in that look, when
  its check asks to drain too. A check or a fix that already runs goes on to its end.
- Today `standing.when` in `internal/kiln/monitor_show.go` ends a monitor's line in `kiln status`. It ends
  `runs at the next kiln monitor run` for a due monitor, and `runs next after <time>` for another. For a monitor
  that is off it ends `off` in place of either, as in `bugs: healthy, last ran 2026-12-05 10:24, off`.
  `kiln monitor show` says nothing of the next run today, and does not change.

### kiln tui

- `kiln tui` words a monitor itself, from `Monitor` in `internal/tui/tui.go`, which `internal/kiln/view.go` fills.
  Today `monitorTitle` in `internal/tui/draw.go` ends the title of a selected monitor's fixes `due`, or
  `next <time>`, from `Monitor.Due` and `Monitor.Next`.
- `Monitor` gains `Off`. For a monitor that is off, `monitorTitle` ends `off` in place of `due` or `next <time>`.
  A narrow title keeps `off` as it keeps those.
- A monitor's row in the monitors panel shows where it stands in a word. The row of a monitor that is off keeps that
  word, is drawn dim, and ends `off`. So the developer sees which monitors are off with none selected, and still
  sees a fix that waits on them.
- `view.go` sets `Due` by the rule a look starts a monitor by, under Windows. It sets `Next` to the time
  `standing.when` shows. So the title of a due monitor outside its windows ends `next <time>`, at the next opening.
- A test in `internal/tui/tui_test.go` holds each form through the model's `View`. No acceptance test drives a
  monitor in a pseudo-terminal, as `CLAUDE.md` says.

### Windows

- `settings` in `internal/kiln/monitor.go` gains `Windows []string`, the key `windows` of `monitor.json`, such as
  `"windows": ["22-6"]`. Each is `<from>-<to>`, two whole hours from 0 to 23, in the machine's time zone. A window
  runs from the start of the hour `from` to the start of the hour `to`. One whose `to` is below its `from` runs
  past midnight. Absent, a monitor may start at any time. `TestSchema` writes the key into `monitor.schema.json`,
  here and in `internal/kiln/defaults/generated/`.
- kiln refuses a monitor with a window of another form, one whose `from` is its `to`, or an empty list. It refuses
  as it refuses any `monitor.json` it cannot read, and the refusal quotes the window.
- The daemon looks within a minute after each hour begins, so it looks as each window opens.
- One rule decides whether a look starts a monitor: `history.due` says it is due now, and the clock is inside one of
  its windows now. `history.due` stays as it is, so a monitor that met a usage limit or lost its connection is still
  due at once. `kiln monitor run` with no name skips a due monitor outside its windows, and writes no ledger line for
  it. `kiln monitor run <name>` runs it.
- A monitor that falls due inside a window, and is first looked at after the window closed, waits for the next
  opening. So does one that fell due while the machine slept through a window.
- `standing.when` shows a time, and decides nothing. For a monitor with windows that a look would not start now, it
  ends `runs next after <time>`. The time is when the monitor falls due, or now for one that is due. Outside a
  window, that time moves to the next opening of one.

### The job, and doctor

- `launchdJob` in `internal/kiln/monitor_install.go` names `kiln monitor daemon` as its program. It sets
  `RunAtLoad` to true, and drops `StartCalendarInterval` and its `minute` parameter. Its `KeepAlive` is the
  `PathState` of the checkout's top. So launchd starts the daemon again when it exits, while that directory
  exists, and never once it is gone. The label, the working directory, the environment and `monitor.log` stay as
  they are.
- Before each look, the daemon checks that the checkout's top still exists. When it is gone, the daemon frees the
  lock and exits, so a daemon that waits in another checkout takes over.
- `kiln monitor install` prints `installed <plist>, which keeps kiln monitor daemon running in <top>`. It still
  runs `launchctl`, so the scenario of test 11 puts a stand-in `launchctl` first on its `PATH`, and reads the job
  under its own `HOME`.
- `kiln doctor` asks whether `daemon.lock` is held, in place of reading each job's file. `launchdServes`, `jobDir`
  and `jobWorkingDir` in `internal/kiln/doctor.go` go. Its note reads `.kiln/monitors/ holds monitors, but no kiln
  monitor daemon runs in this repository: run kiln monitor install, or run kiln monitor daemon`.

### Docs, and what the change breaks

- The package doc of `internal/kiln`, under Monitors, holds each rule above. `help.txt`, the usage in
  `cmd/kiln/main.go`, `README.md` and `docs/reference.md` name the daemon where they name the hourly job.
- `takes` in `cmd/kiln/main.go` lists `daemon`, `off` and `on` among the commands of `kiln monitor`. `off` and
  `on` take the names `run` and `show` take. The usage error of `monitor`, in the same file, names the three.
- These hold today's forms, and change with them:
    - `internal/kiln/monitor_install_test.go`: `TestLaunchdJobEnv` passes the minute.
    - `internal/kiln/doctor_test.go`: the note's text, the case of a job in another checkout, and
      `TestDoctorJobWithoutDir`. The last two test `launchdServes`, and go with it.
    - `uat/testdata/setup/doctor.txtar`: its check of the note moves to the new words.
    - `cmd/kiln/main_test.go`: the list `kiln complete monitor` prints.
    - `uat/testdata/setup/help.txtar`: the usage error of `kiln monitor`, and the usage line of `kiln monitor install`.

## Alternatives Considered

### Each operating system's timer

- **Pros**: No process of kiln's lives between runs. launchd and systemd already start a job after a sleep.
- **Cons**: Each system gets its own installer, and its own reader in `kiln doctor`. A window opens when the timer
  next fires, at the minute of the install. No test shows when either timer fires.
- **Reason for Rejection**: The developer chose the daemon on 2026-12-05. The guide asks for one mechanism, proved
  once, and two timers split the schedule where no test of kiln's reaches it.

### A look each minute

- **Pros**: A monitor runs within a minute of falling due, and of being turned on.
- **Cons**: `history.due` was written for an hourly look. Its 30 minutes of slack would run an hourly monitor each
  30 minutes. A monitor that met a usage limit, lost its connection or was refused is due at once, so it would run
  again each minute. A monitor with `"hours": 0` would too.
- **Reason for Rejection**: Each of those rules would need a delay of its own, and no goal needs the minute. The
  three reviewers of this spec found the fault in its first draft, which looked each minute.

### A daemon that replaces itself when kiln changes

- **Pros**: The new daemon starts with no help from launchd, so a daemon started by hand goes on too.
- **Cons**: It hands a lock across an `exec`, and can start a binary an install has half written, with nothing to
  start it again.
- **Reason for Rejection**: A daemon that exits leaves the restart to the job, which tries again until the binary
  is whole. A look that is a child process already runs the installed kiln.

### kiln init restarts the job

- **Pros**: The daemon compares no file. A developer who updates kiln often runs `kiln init` next.
- **Cons**: kiln has no update command, so nothing runs when a binary is replaced. A developer who runs no
  `kiln init` keeps the old daemon. `kiln init` would call `launchctl`, and `systemctl` on Linux.
  `kiln doctor` changes nothing today, so it could only note an old daemon.
- **Reason for Rejection**: The developer chose the daemon's own exit on 2026-12-05. The one sign each update gives
  is the binary that changed, and the daemon is the process placed to see it.

### The off switch as a key of monitor.json

- **Pros**: One file says how a monitor runs, and git shows who turned it off.
- **Cons**: Each change is a commit to main, which runs the gate, about three minutes in this repository. A project
  that drops a monitor deletes its directory today, and `kiln init` leaves it deleted.
- **Reason for Rejection**: The developer chose the command on 2026-12-05. kiln serves a developer who works alone, and
  sets the monitors up once, in one checkout. So a switch that holds for one clone loses nothing.

### One window for every monitor, in kiln.json

- **Pros**: One line covers each monitor, and any added later.
- **Cons**: No monitor can differ. The `bugs` monitor runs each hour, so a bug filed in the morning is fixed that
  day, and one window would hold it to the night with the rest.
- **Reason for Rejection**: The developer chose a window for each monitor on 2026-12-05. A default in `kiln.json`
  that a monitor replaces can follow, once the repeated line shows the need.

### One spec for the scheduler and the port

- **Pros**: One build, and one approval.
- **Cons**: kiln proves each acceptance test fails on main, on the developer's Mac. The scheduler's tests can. A test
  of Linux's code cannot, until the gate has a Linux to run in.
- **Reason for Rejection**: The developer chose two specs, this one first, on 2026-12-05. With `linux` first, the
  port would write a systemd timer and a second reader in `kiln doctor`, and this spec would delete both.
