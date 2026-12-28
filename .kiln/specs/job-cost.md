# kiln tells what each job cost, and what it ran with

## Overview

Two days of work in kiln and jig cost $506 at list prices. Nobody could see which job took how much of that without a
program that reads Claude Code's transcripts. To compare two models, two efforts or two texts, one needs what each job
cost and what it ran with, side by side.

## Goals

- Whoever looks at the board sees what each job has cost so far, and what one cost that is over.
- kiln's log keeps the cost, the model and the effort of each job, so that two jobs can still be compared weeks later.
- The log also tells what of that went to each review, and which session it was, so that a program can look closer at a
  job that stands out.
- An agent gets the same from `kiln status`, and from `kiln events` and `kiln wait` as a job ends.
- The developer can ask their coordinator what the past week cost, and it finds the answer in kiln's log.

## Non-goals

- A limit in dollars. The developer wants none for now: they have seen adverse effects of one.
- Settings for the model or the effort of a kind of job.
- The cost of sessions that kiln did not start. A coordinator is one that it did.
- Sums on the board or in a command, such as by week or by monitor. The developer may want them on the board later, if
  they ask for them often.

## Acceptance tests

### 1. A job at work

- **Given**: a job whose session has an agent of its own at work.
- **When**: someone looks at the board, or runs `kiln status`.
- **Then**: they see what the job has cost so far, its agents included. It grows as the session goes on.

### 2. A job that is over

- **Given**: a job that landed, and whose tab has closed.
- **When**: someone looks at the board, or at the log.
- **Then**: the cost is still there, and the log has the model and the effort beside it.

### 3. What a review cost

- **Given**: a job whose session had its work reviewed twice.
- **When**: someone looks at the log.
- **Then**: it tells what each review cost, apart from the rest of the job.

### 4. More work after the landing

- **Given**: a job that landed, and that the developer then told more.
- **When**: that work lands too.
- **Then**: kiln tells what both cost together, and counts nothing twice.

### 5. A session that goes on in a new tab

- **Given**: a job whose tab was closed while it was at work, as when the laptop restarts.
- **When**: kiln goes on with it.
- **Then**: its cost holds what the session cost before, and counts nothing twice.

### 6. The developer's own status line

- **Given**: one developer with a status line of their own in Claude Code, and one without any.
- **When**: each looks at the tab of a job.
- **Then**: the first sees their line as before. The second sees no line that they did not set up.

### 7. kiln does not know the cost

- **Given**: a session that has told no cost, such as one that has only just started.
- **When**: someone looks at the job.
- **Then**: no cost stands there, and not `$0`. The job works and lands as ever.

### 8. The past week

- **Given**: a log of two weeks, with jobs that landed, one that was dropped, one still at work, and a coordinator that
  has been open since before the week began.
- **When**: an agent that knows only the log is asked what the past week cost, and what of it went to each monitor, to
  specs and to the coordinator.
- **Then**: it can tell. The sum holds what was spent in that week, counts nothing twice, and leaves out what the
  coordinator cost before it.

## Constraints

- **Decision**: on the board, the cost stands in the row of each job, beside how long it has run, as in `12m $3.40`. The
  developer chose that place, since it shows at a glance which job gets costly.
- **Decision**: the cost is what Claude Code says it is, at list prices. kiln keeps no prices, since they change.
- **Fact**: a transcript has Claude Code's own total, in its lines of type `cost-state`, only once the session exits.
  Work lands before that.
- **Fact**: Claude Code gives the command of a status line JSON on standard input, each time that what the session shows
  changes. `cost.total_cost_usd` there includes subagents, and the exit adds cents at most. `model.id` and
  `effort.level` stand beside it. The session `efficiency-c` measured this on 2026-12-28, and its sample is
  `~/Library/Caches/efficiency-trial/statusline/status.jsonl`. After `--resume` the session keeps its ID, and the total
  goes on from what the exit wrote.
- **Limit**: whatever goes wrong with the cost keeps no work from starting or landing.
- **Limit**: the build may try things with at most four real sessions, small ones where a small one shows it.
