# Spec 19: A session runs the app it builds

Status: Approved, 2026-12-05

## Overview

A session that changes a web page should look at the page before it ends its turn. To do that it runs the app it
builds, as a server that keeps serving across its commands, while a browser loads the pages. The browser needs
nothing new: an MCP server from `mcpServers`, such as Playwright's, runs outside the sandbox and reaches a port the
session listens on. The need showed on 2026-12-05, in a build of odh's web pages.

Two parts of this work today, and no session knows of either:

- A session's command starts a server in the background, and the server outlives the command. A later command of the
  session reaches its port. In a real session, zsh's `&!` was tried. `nohup` fails in the sandbox, and so do
  `pkill`, `pgrep` and `ps`, since the sandbox hides the process list.
- kiln stops the server. kiln runs each session of a build or a fix by `proc.RunSession`, which kills every process
  the session started when its run ends: when the session exits, when a usage limit or its silence ends it, and when
  kiln is interrupted. A measurement on 2026-12-05 showed it for a listener that zsh and bash each started with
  `& disown`, through `proc.RunSession` alone, with no real session. No test in the repository holds it. A
  `kiln tend` session is the developer's own: it runs attached, and kiln kills nothing of it.

What is missing:

- No session is told how to start a server, how to stop one, or that kiln stops it.
- Each session of a project starts the app on the same ports. Two sessions that run at once, such as a build
  session and its verify session, or a build in each of two repositories, cannot both bind them.

## Goals

- A session of a build or a fix starts the app it builds from its own shell, and the app serves across the session's
  commands.
- Each run of a session is given ports of its own: enough for an app that opens several, and for each subagent that
  runs the app. No two sessions of one user that run at once are given the same port, whichever repositories they
  build.
- A session is given the same ports in each of its runs, while no other session holds them.
- kiln tells each session of a build or a fix how to start a server, how to stop one, and that kiln stops each when
  the run ends. A session starts its servers again in each later run.
- A test holds what kiln does today: no server a session started outlives the session's run.

## Non-goals

- Starting a browser. `mcpServers` already runs one outside the sandbox, such as Playwright's MCP server.
- A server for the developer to use while no build runs.
- Services the app needs beyond its own binary, such as Postgres. A project whose app needs one names how it runs in
  its agent file, with how a session starts one and removes one that an earlier run left. kiln stops no container
  that Docker runs, and gives the gate no ports.
- Claude Code's background tasks. They stay off, and a session starts a server from its own shell, as the developer
  chose on 2026-12-05.
- Stopping the servers of a session whose kiln was itself killed. Nothing watches that session's processes.
- The section "How this project runs its app" of the build agent's file, which `kiln init` writes. The developer's
  session commits it on main with this spec. A build cannot: `TestOwnInitRecord` fails until kiln's own
  `.kiln/generated/init.json` records the new default, and no build session writes under `.kiln/`. The build of
  spec 17 stopped at its gate for that reason.

## Open Questions

<!-- Keep each question here, across sessions, until it is answered. Then move the answer to where it belongs. -->

## Acceptance tests

### 1. A session's command finds a port of its own

- **Given**: an approved spec, queued.
- **When**: kiln builds it, and a command of its build session reads the port kiln gave the session.
- **Then**: the command finds a port, and listens on it.

### 2. Two sessions that run at once are given different ports

- **Given**: an approved spec, queued, in a project whose workflow runs the build session and the verify session at
  once.
- **When**: kiln builds it, and each session reads its ports while the other still runs.
- **Then**: no port that one session was given is among the other's.

### 3. A session's later run is given the same ports

- **Given**: an approved spec, queued, whose build fails the gate once, so its build session runs twice.
- **When**: kiln builds it, and a command of the build session reads its port in each run.
- **Then**: the command finds the same port in both runs.

## Technical Plan

The output form each Then reads: a session's commands find `KILN_PORT` in their environment. It holds a decimal
port, the first of 10 that follow one another, so the session's ports are `KILN_PORT` to `KILN_PORT` + 9. A
scripted Bash step already sees each variable kiln gives the session, as `toolEnv` in
`internal/scenariotest/claude_session.go` shows, so `internal/scenariotest` does not change.

### Ports

- A new file, `internal/kiln/ports.go`, holds the one rule: a block is 10 ports, and its first port is 20000 plus a
  multiple of 10, below 30000. macOS gives a listener on port 0 a port from 49152 up, so no such listener takes one.
- kiln takes a block for each run of a session, in `runOnce` of `internal/kiln/build.go`, around its call of
  `claude.Run`, and lets it go when the run ends. `runOnce` runs each session of a build or a fix, whatever its
  role. A `kiln tend` session gets no block.
- The search for a block starts at one the session's ID picks, by a hash, and goes on to the next, around the range.
  So a session is given the same block in each run, while no other session holds it. kiln takes the first block that
  it can lock and that is free.
- The lock is a `flock` on `<user cache dir>/kiln/ports/<first port>`, tried without blocking, as `lockCommands`
  in `internal/kiln/lane.go` tries its own. kiln holds it for the run. The kernel drops the lock of a kiln that dies,
  so no block stays taken. The directory is one user's, so the lock holds among that user's kilns.
- A block is free when no port of it answers a connection, to `127.0.0.1` or to `::1`. A listener on every
  address answers both. kiln connects and binds nothing: Go binds with `SO_REUSEADDR`, so a bind to `127.0.0.1`
  would succeed beside a listener on another address. The check skips a block that another program serves on, or a
  server that a killed kiln left.
- With no block free, `runOnce` answers an error that names the range. The error stops the build, or ends the fix,
  as the error for a session that kiln killed for silence does.
- `claude.Launch` gains `Env []string`, the variables a session's environment gains. The variables that `Run`
  sets itself come after, so they win. kiln sets `KILN_PORT` there. `internal/claude` names no variable of kiln's.
- `TestFacts` in `internal/kiln/facts_test.go` gets a row for each number a doc states: 10, 20000 and 30000.

### What each session is told

`sandboxed` in `internal/kiln/sandbox.go` ends the system prompt of each session of a build or a fix with
`internal/kiln/contract/sandbox.md`. That file gains these facts, in the build's own words, which the `prose`
agent judges:

- One command starts a server and keeps its process ID, since each command runs in a shell of its own:
  `<command> >"$TMPDIR/app-$KILN_PORT.log" 2>&1 & disown; echo $! >"$TMPDIR/app-$KILN_PORT.pid"`. zsh and bash both
  take it. The server keeps running after the command returns. `nohup` fails in the sandbox.
- Only a server starts that way: a program that must serve while other commands run. A command that ends, such as a
  test suite or a build, runs as any command does, and the session waits for it.
- `$KILN_PORT` is the first of 10 ports that no other session is given. A server the session starts by hand listens
  on `localhost`, on those ports alone. A session that hands the app to subagents gives each subagent one of the 10
  ports. Each server's log and process ID file carry its port, so no two servers share one.
- A test's own listener takes port 0, never `$KILN_PORT`: the gate runs the tests with no such variable.
- The sandbox hides the process list, so `pkill`, `pgrep` and `ps` fail. A session stops a server with
  `kill "$(cat "$TMPDIR/app-$KILN_PORT.pid")"`.
- A session connects to no local port outside its own 10. Another session's server may hold work that the session
  is denied.
- kiln kills each process the session started when its turn ends. Each message kiln sends after that starts a new
  run: the servers are gone, and the session starts them again. It reads `$KILN_PORT` at the start of each run,
  and uses no port it read in an earlier run.
- A container that Docker runs is no process of the session. kiln stops none, so one outlives the run.

### Tests

- A new test in `internal/proc/run_test.go` holds what `RunSession` does today, so it passes on main. zsh and bash
  each start a listener with `& disown`, with the working directory inside `Command.Dir` and outside it. The port
  refuses a connection once `RunSession` returns: after the shell exits, and after its ctx ends.
- A test of `internal/kiln/ports.go` holds the rule of a block. Two blocks held at once share no port. A block is
  skipped while one of its ports has a listener on `127.0.0.1` or on `::1`. A block let go is taken again, and by
  the same session ID first.
- The three acceptance tests are scenarios under `uat/app-server/`, as `.kiln/agents/verify.md` says.

### Docs

- The doc of package `kiln` states the rule of a block, in "Files" for the lock's directory and in "Agents" for the
  variable. The doc of package `claude` says what `Launch.Env` adds.
- `docs/reference.md` says, under "allowedHosts, allowUnixSockets, writablePathCommands and mcpServers", that a
  session may run the project's app, and points to the package doc for the rule.

## Alternatives Considered

### Claude Code's background tasks

- **Pros**: The model already knows the tool. Claude Code keeps each task's output in a file, and stops a task by
  its ID.
- **Cons**: Claude Code's docs say a `claude -p` run waits for a task that still runs when the last turn ends, up
  to the task's time limit. So a session that forgets its server holds its run open. Without the variable, Claude
  Code also moves a command that timed out to the background, where today it stops the command. The developer turned
  the tasks off because a session gives one a wait that may never end, and then sits there.
- **Reason for Rejection**: kiln's own kill already ends each server, and needs nothing from the session.

### A kiln command that starts the server outside the sandbox

- **Pros**: kiln would know each server by name, and could stop one before the run ends.
- **Cons**: The app is code the session wrote, and would run with no limit on its files or its network.
  `sandbox.excludedCommands` would have to name the command in each session's settings.
- **Reason for Rejection**: kiln's kill reaches a sandboxed server too, so the sandbox need not open.

### kiln starts the app, from a key of kiln.json

- **Pros**: No session could forget the app, or start it wrong.
- **Cons**: A session that changes the app's code must start the app again to see the change, so the session needs
  the command anyway.
- **Reason for Rejection**: The developer asked that the agent boot the app.

### The app picks its own ports

- **Pros**: A listener on port 0 gets a port no one holds, with no code in kiln.
- **Cons**: Each project's app must take port 0 and print what it got, for each port it opens. odh's node opens four.
- **Reason for Rejection**: A block from kiln works for an app that takes only a port number, and the developer chose
  it on 2026-12-05.

### Servers that live through a usage limit's pause

- **Pros**: A resumed session finds its app serving.
- **Cons**: The servers hold their ports and memory for hours with no session to use them. `proc.RunSession` would
  need an exception to its kill, and the block's lock would have to outlive the run.
- **Reason for Rejection**: A session starts its servers again after any resume, such as after kiln kills it for
  silence. The developer chose that for a pause too, on 2026-12-05.

### A session's block, recorded in kiln's state

- **Pros**: A session's later run would ask for the very block its first run held.
- **Cons**: A new field of kiln's records, written at each run, for a number the session's ID already picks.
- **Reason for Rejection**: A search that starts from a hash of the session's ID finds the same block, with no
  record.

### Ports for the gate too

- **Pros**: A test that reads `KILN_PORT` would pass in the gate as in the session.
- **Cons**: Tests of one package would still share the port, and each project's tests would come to need kiln.
- **Reason for Rejection**: A test's listener takes port 0, which needs nothing from kiln.
