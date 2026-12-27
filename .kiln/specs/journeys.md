# Take kiln through its main journeys in the real Rex and Claude Code

## Overview

`mise run journeys` takes kiln through what its users do most, in the real Rex and the real Claude Code, with a script
in place of the model. So it costs no tokens. The tests of the gate use a stand-in for Rex, and twice on one day they
passed while kiln was broken with the real one.

## Goals

- Whoever works on kiln can see whether it works with the Rex and the Claude Code on this Mac.
- A break shows by the next morning, and a session starts on it.
- No release goes out while a journey fails.

## Non-goals

- Whether a model does what kiln tells it. Real builds show that.
- The Rex app, such as whether return brings a tab to the front.
- The gate and CI, which go on without Rex and Claude Code.
- A journey for each feature. One is added where a break got past everything else.

## Acceptance tests

### 1. The five journeys

- **Given**: a kiln that works.
- **When**: someone runs `mise run journeys`.
- **Then**: it names each journey, and that it passed:
  - an approved spec is built, and lands
  - a filed bug is found, fixed, and lands
  - work on a file that `"ask"` names waits, and one accept on the board lands it
  - a session whose tab was closed goes on where it was after return on the board, and its work lands
  - two jobs in two Rex sessions both show on the board as at work, with their screens

### 2. A break that only the real Rex shows

- **Given**: kiln as of 239639c, which took each tab in another Rex session for closed.
- **When**: the journeys run on it.
- **Then**: only the one with two Rex sessions fails, and says what it waited for and what the board showed. The other
  four pass.

### 3. In the night

- **Given**: the monitor `journeys`, and a main on which one of them fails, be it that kiln changed, or that an update
  of Rex or Claude Code broke it.
- **When**: its time comes.
- **Then**: a session starts on it, and knows which journey failed and how. Its work lands only once the journeys pass.
  On a main where all pass, no session starts.

### 4. Beside the developer's own work

- **Given**: a developer whose Rex is open, with jobs of kiln at work.
- **When**: the journeys run, or are cut off halfway.
- **Then**: their tabs, their repositories, their schedule and their Claude Code settings are as before, and nothing
  that the journeys started still runs.

### 5. A release

- **Given**: a main on which a journey fails.
- **When**: the developer pushes a tag such as `v0.2.0`.
- **Then**: the push stops, and names the journey.

## Constraints

- **Decision**: code alone decides whether a journey passed. No model runs, and nothing reaches Anthropic.
- **Decision**: a git hook in `lefthook.yml` holds back the tag, for the developer and for agents alike. `--no-verify`
  is the way past it.
- **Limit**: kiln gets no setting and no way of its own for this. The journeys use what any user has, and start Claude
  Code by the command that kiln has built in, since another one would hide a break in it.
- **Fact**: lefthook 2.3.3 does not add a new kind of hook to a clone that has its hooks already, and git then pushes
  without a word. `mise run hooks` adds it.
- **Fact**: `rex server run --listen unix://<path> --state-dir <dir> --restore=false` starts a server beside the
  developer's, and `REX_SERVER` has `rex` use it. Tried on 2026-12-27.
- **Fact**: Claude Code 2.1.358 takes a scripted server as `ANTHROPIC_BASE_URL`, with any `ANTHROPIC_API_KEY`. With
  `CLAUDE_CONFIG_DIR` it has settings of its own, and a `.claude.json` there can hold the answers to what it asks on its
  first start. In a tab of such a Rex server, a turn with one command and its hooks took a third of a second. Auto mode
  takes the script too. It loads no `CLAUDE.md` or rule from a project in a session's scratch folder.
