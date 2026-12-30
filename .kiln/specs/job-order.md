# Jobs that wait for others, and landings that wake nobody

## Overview

A coordinator can start all the work that is settled at once, and say what has to land first. kiln then starts each job
when its turn comes. A landing alone no longer costs a turn of the coordinator: kiln keeps the news, and hands it over
with the next thing that needs one, or once nothing that was started for it can go on by itself.

Today each landing wakes the coordinator with its whole context. In odh, the night of 2026-12-30 cost $62.59 in 31
turns, while the developer was away. 20 landings woke it. After 7 of them it did nothing at all. After 7 others it
started jobs, among them four that had waited for one landing. The order of the work stood in its notes and its head,
and specs that had to wait lay uncommitted.

A few of those turns were worth it. One landing had `filed` a bug that became the next job, and a look after another
found that a search showed people food they are allergic to. So the coordinator still gets a turn at the end, with all
that landed before it.

## Goals

- Work that is approved starts by itself, as soon as what it needs has landed. Nobody has to be there.
- The coordinator is woken where something waits for a decision, and once when no job that was started for it can go on
  by itself. It then knows all that landed meanwhile.
- The developer sees on the board what waits, and for what.

## Non-goals

- A limit on how many jobs run at once.
- kiln finding out by itself which jobs would conflict.
- Changing what the board tells the developer of a landing.

## Acceptance tests

### 1. A spec waits for another

- **Given**: the job `split-web` is at work.
- **When**: someone runs `kiln build own-tip --after split-web`.
- **Then**: the spec is approved and on main, no session starts, and the board shows that `own-tip` waits for
  `split-web`. Once `split-web` lands, the session of `own-tip` starts from a main that holds its work.

### 2. A chain runs overnight

- **Given**: three specs, each after the one before, and nobody at the laptop.
- **When**: the first one lands.
- **Then**: the second starts, and after it the third. The coordinator takes no turn until the third one has landed, and
  then one, with the news of all three.

### 3. A job waits for several

- **When**: a spec was started with `--after` for two jobs, and one of them landed.
- **Then**: it still waits, and the board names the one that is left.

### 4. A named report waits too

- **When**: someone runs `kiln run bugs bugs/x.md --after ready-ticket`.
- **Then**: the fix starts once `ready-ticket` landed.

### 5. What it waits for does not land

- **Given**: `own-tip` waits for `split-web`.
- **When**: `split-web` is dropped, or ends with nothing to land.
- **Then**: `own-tip` does not start. The coordinator hears of it, and can have it start, wait for another job, or be
  dropped. While `split-web` waits for an accept, `own-tip` just goes on waiting.

### 6. The order changes

- **When**: someone runs `kiln build own-tip` again, with another `--after` or with none.
- **Then**: it waits for that, or starts at once. A job that landed already holds nothing up. A name that no job has,
  and an order that goes round in a circle, are refused with the reason.

### 7. Landings wait while others are at work

- **Given**: a coordinator that has ended its turn, and six jobs of specs and named reports.
- **When**: five of them land.
- **Then**: it takes no turn. As the developer next writes to it, it knows of all five what it would have heard of each,
  before it answers. The same holds as something else wakes it.
- **And**: once the sixth lands, it gets one turn with all that it has not heard yet.

### 8. A job that waits for someone holds no news back

- **Given**: one of six jobs waits for an accept since 23:00, and another waits for that one to land. The coordinator
  heard of the accept.
- **When**: the other four have landed by 2:00.
- **Then**: it gets one turn with the news of the four. The same holds where a job waits for an answer, is stuck, or
  waits for one that was dropped.

### 9. What a monitor starts by itself wakes nobody

- **When**: a job lands that a monitor started by its own look, or by `kiln run bugs` without a report.
- **Then**: the coordinator takes no turn, also where no other job is at work, and hears of it with the next news. Such
  a job at work holds no news back either.

### 10. What needs someone still wakes it

- **When**: a job asks something, waits for an accept or is stuck, or a monitor breaks.
- **Then**: the coordinator hears of it as soon as today, and of what landed since with it.

### 11. No news is lost

- **When**: the coordinator's context is compacted, its session is closed and opened again, or kiln is killed, while
  kiln keeps news for it.
- **Then**: it still hears of each landing, and of none twice.

## Constraints

- The developer chose that landings reach the coordinator together, once its jobs are over. If only another need woke
  it, what a job found overnight would wait until morning.
- The order is given with the command and not in the spec. A spec says what to build, and goes from main once that is
  done.
- What counts as started for the coordinator is each job of `kiln build`, and each fix of a report that `kiln run`
  names, whoever typed it. So kiln has no need to note who did.
- `kiln run <monitor> <report>` comes with the job `run-one-report`, and this spec's job starts once that has landed. It
  adds only `--after` to it.
- A job that waited builds what main holds of its spec as it starts.
- What a job `changed` or `left` does not hold up the one that waits for it. That one's session works from main as it
  is, and asks where its spec no longer fits.
- A laptop sleeps and restarts. A job that waits is still there afterwards, and starts where its turn came meanwhile.
- `plugin/agents/coordinator.md` says how to give an order, and that landings come later and together, so that a
  coordinator does not look for them.
- Try it with at most three paid sessions. A job in a scratch repository can be as small as one line.
