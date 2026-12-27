# Agents and scripts hear what kiln's jobs do

## Overview

`kiln wait <job>` returns once a job is over or needs the developer. `kiln events` tells of every job as it happens.
Both follow `rex wait` and `rex events`.

Today only the board tells of this. A session that coordinates jobs asks `kiln status` again and again, or reads kiln's
own files with a script of its own. Those files say nothing of a question that a session asks in its tab.

## Goals

- An agent or a script learns that a job landed, ended or needs the developer without asking twice.
- What it hears is enough to act on: which job, what happened, and what the session asks, so that an agent can answer
  what the developer has settled already.
- Hearing it costs few tokens.

## Non-goals

- News for the developer. The board shows it, and tells Rex.
- Who may accept work. That stays as it is.
- Sessions that are no job of kiln's.

## Acceptance tests

### 1. A job lands

- **Given**: a job at work.
- **When**: an agent runs `kiln wait <job>`, and the work lands.
- **Then**: the command prints nothing until then. It ends within seconds of the landing, with success and one short
  line.

### 2. A job needs the developer

- **Given**: an agent that waits for a job, with the board closed.
- **When**: the job's session asks a question, kiln cannot go on with the job, or its work is ready for an accept.
- **Then**: the wait ends, and says which of these it is and what is asked. A script can tell it from a landing by the
  exit status. Of ready work it says that it waits for the developer to look at it, and it names no command that accepts
  it. Until the job has its answer, another `kiln wait` ends at once with the same. After that, it waits again.

An agent can answer a question to its end: `kiln say <job> Next` goes on from several choices, and
`kiln say <job> Submit answers` sends the answers off.

A session that seems to do nothing, or whose tab is closed where no kiln goes on with it, is told of after 5 seconds. As
it starts, it looks the same for a moment.

### 3. The job was over before

- **Given**: a job that landed, was dropped or had nothing to land an hour ago.
- **When**: someone runs `kiln wait <job>`.
- **Then**: it ends at once and says how the job ended. It succeeds only where the work landed. A job that was dropped
  or had nothing to land gives a status of its own. For a name that no job had, the command fails, and says so.

A wait for more work of a job that landed before goes by what becomes of that work. If it is dropped, the wait does not
succeed, though the board goes on to list the landing.

### 4. Several jobs at once

- **Given**: three jobs at work, and `kiln events` running.
- **When**: one lands, one asks a question, and the gate sends the third back to its session.
- **Then**: it began with a line on each job at work or waiting, and on each that ended within the last 10 minutes, with
  how it ended. So a watch that was cut off and starts again misses nothing. It then gives a line for the first and one
  for the second. The third shows only with `--all`, as does each other step.

Whoever was away for longer runs `kiln events --since 2h`, which begins with what ended in that time.

### 5. A program reads along

- **Given**: a job whose session ends with a report of many lines.
- **When**: it lands while `kiln events --json` runs.
- **Then**: that is one line of JSON with the whole report. Without `--json`, it is one short line of text.

### 6. A monitor cannot look

- **Given**: `kiln events` running, and a monitor whose check fails to run.
- **When**: the monitor is due.
- **Then**: a line names the monitor and what went wrong. While it stays broken for the same reason, no further line
  comes. Two reasons are the same where only numbers in them differ, such as the time.

A watch that starts again begins with that line too, if the last look was within its time.

## Constraints

- **Decision**: `kiln events` tells only of what is over or needs someone, unless it gets `--all`. Claude Code's Monitor
  wakes a session for each line, and each time the session reads its whole context again. On 2026-12-27, 45 of 176
  events were a landing or work ready for an accept.
- **Decision**: it looks back 10 minutes unless told otherwise, since old news fills an agent's context for nothing. On
  that day, at most 5 jobs ended within 10 minutes, and 18 within an hour.
- **Decision**: "needs the developer" means what the board shows under WAITS ON YOU, a question in the session's tab
  included. kiln's log does not hold that one.
- **Decision**: the board, what it tells Rex, `kiln status` and both commands share one way to tell what a job came to
  and whom it waits for, so that no two of them disagree. Rex gets what is true now, and a subscriber gets what changed.
  The commands work with the board closed.
- **Decision**: a session that starts a build does not wait for it, since the board tells the developer already.
  `kiln build` names `kiln wait <job>` in what it prints, for an agent that has a use for it.
- **Fact**: Claude Code's status names only the first part of a question with several. What is asked is the part that
  the tab shows now, with its answers. Where only the developer can go on, as with a permission, the line says so.
- **Limit**: each command costs no more than an open board, which on 2026-12-27 took 2% of one core with the processes
  it starts. At 10%, the board was a bug.
