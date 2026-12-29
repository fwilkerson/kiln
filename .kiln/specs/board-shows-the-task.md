# The board shows what a session was given, and its terminal only when it asks

## Overview

Whoever selects a session on the board sees its terminal, live. Most of that is output that scrolls by, and says little
about what the job is for. The developer would rather read the task there. What they do value in the terminal is the
status line, and what the session asks them.

## Goals

- A job at work shows what it was given, as rendered Markdown: its spec, its bug report, or what its monitor found.
- The status line of its session stays in sight beside that, and is up to date.
- A session that asks a question or for a permission shows its terminal, as today, and can be answered from the board.
- A session without a task shows its terminal, as today. That is the coordinator, and each session that kiln did not
  start.

## Non-goals

- Work that waits for the developer, or that is over, shows what it does today.
- No status line of kiln's own. The one that the developer set up in Claude Code is what they want to see.

## Acceptance tests

### 1. A job at work

- **Given**: a session that builds a spec, and asks nothing.
- **When**: the developer selects it on the board.
- **Then**: they read the spec from its top, rendered, and can scroll to its end. The status line of the session stands
  beside it whole, the cost at its end included, and changes as the session goes on.

### 2. The session asks something

- **Given**: the developer reads that spec, and has scrolled down in it.
- **When**: the session asks a question, or for a permission.
- **Then**: its terminal takes the place of the spec, and they can answer as today. After the answer, the spec is back
  where they were in it.

### 3. A job of a monitor

- **Given**: one job that fixes a bug report, and one for something that a check found and no file describes.
- **When**: the developer selects each.
- **Then**: they read the report, and for the other one what the check found and what the monitor asks for.

### 4. A session without a task

- **Given**: a coordinator, or any other session that kiln did not start.
- **When**: the developer selects it.
- **Then**: they see its terminal, as today.

### 5. No status line

- **Given**: a developer who has set up no status line in Claude Code.
- **When**: they select a job at work.
- **Then**: they see the task, and neither an empty line nor a piece of something else.

## Constraints

- **Decision**: no key shows the terminal of a job at work on the board, since its tab is one key away. So whoever says
  something to such a session with `m` reads the reply in its tab. The developer sees with use whether they miss it.
- **Decision**: the board shows the status line as the developer's own command prints it, colors and all, though the
  list has the cost too. So what they change there shows on the board, and kiln knows nothing of what is on it.
- **Decision**: the status line stands with the selected job alone, and the list stays as it is. There it would take the
  room of what each session says it is doing.
- **Decision**: `s` opens the task over the whole board, as it does for work that waits for the developer.
- **Decision**: the board shows the spec or the report in the version that the session last read, since that is what it
  works on.
- **Fact**: Claude Code cuts the status line where the tab is too narrow, so the terminal may lack its end. The
  developer's own command, which `kiln statusline` runs, prints it whole.
- **Limit**: the board reads no more from Rex and git each second than it does today.
- **Limit**: at most one short paid session to try things with. `mise run journeys` shows how to have the real Claude
  Code answer from a script, which costs nothing.
