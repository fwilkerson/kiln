# The board finds a job by its name or kind

## Goals

- A developer finds a job among many, at work or long over, by typing a part of its name or its kind.
- LATELY is short enough to look through for someone who does not know what to type.

## Acceptance tests

### 1. Find a job

- **Given**: a board with jobs at work, and months of jobs that are over.
- **When**: the developer presses `/` and types `gate`.
- **Then**: with each letter, every section shows only what has that in its name or kind. LATELY then searches all that
  is past. The board shows what it is filtered by, so that a short list is not taken for a quiet day. They can act on a
  row that they found as on any other, once return ended the typing. `esc` brings everything back.

### 2. Find a kind

- **Given**: the same board.
- **When**: they type `bug`, `spec` or a monitor's name.
- **Then**: they see the fixes of bugs, the builds of specs, or the jobs of that monitor.

### 3. Something waits for them

- **Given**: a filter that work under WAITS ON YOU does not match.
- **When**: they look at the board.
- **Then**: that work is there all the same.

### 4. Look through what is past

- **Given**: more than 25 jobs that are over.
- **When**: they look at LATELY with no filter.
- **Then**: it holds the last 25. A last line says how many are older, and that `/` finds them.

## Constraints

- **Limit**: typing stays smooth with a year of history. That is some 65,000 events in the log, where a key press takes
  9 ms of CPU time today.
