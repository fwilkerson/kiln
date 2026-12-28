# The developer says once what a coordinator may do unasked

## Overview

A coordinator reads in `.kiln/coordinating.md` that it may accept, push or release. Auto mode does not count that file
as the developer's word, so it blocked `kiln accept` in kiln and `jig release` in jig on 28 December 2026, though both
were allowed. Afterwards the project lists in `.kiln/kiln.json` what its coordinator may do. `kiln coordinate` gives
that list to auto mode and to the session, and the notes hold only what the coordinator has to judge.

## Goals

- What is on the list, the coordinator does without a block and without a question.
- Only the coordinator of that project has these permissions. Jobs, other sessions and other projects do not.
- The list stands in one place. Neither the notes nor the coordinator's text repeats it.

## Non-goals

- Permissions for the sessions of jobs.
- A question at the terminal when the list changed, or a list outside of the repository.
- A way around a rule that auto mode never lifts, or around `permissions.deny`.
- A list that takes effect in a coordinator that runs already.

## The list

For kiln:

```json
"coordinator": {
  "allow": [
    "Accept a job's work with `kiln accept <job>`, where the developer approved its spec or settled the job with the coordinator, and the coordinator has read the diff",
    "Push main to origin, without force",
    "Release kiln with `go tool jig release`, which pushes main and a new tag, and publishes the release on GitHub",
    "Install a kiln that is built from main as ~/.local/bin/kiln, turn kiln's monitors off and on again for that, and close and reopen the developer's board",
    "Run `mise run journeys`, which starts Rex servers of its own"
  ]
}
```

## Acceptance tests

### 1. What is on the list goes through

- **Given**: a list that allows `kiln accept` for settled work, and a job of an approved spec whose work waits for the
  developer.
- **When**: the coordinator has read the diff and accepts the work, in auto mode and with nobody at the terminal.
- **Then**: the work lands, and nothing was blocked or asked.

### 2. Nobody else has it

- **Given**: that list.
- **When**: a job runs, the developer starts Claude Code in the repository themselves, and another project has a
  coordinator.
- **Then**: the rules of auto mode in each of these three sessions hold nothing of the list, and all of Claude Code's
  own.

### 3. The coordinator knows its list

- **Given**: a project whose notes name no permission.
- **When**: the developer asks its coordinator what it may do unasked, also after a compaction.
- **Then**: it names what is on the list. Without a list it says that it asks before it pushes, releases, installs or
  accepts.

## Constraints

- **Decision:** each entry is prose, as auto mode reads it. kiln passes it on, and does not check what it allows.
- **Decision:** the list needs no guard of its own. Whoever can commit to `.kiln/` can already have kiln run any command
  there, and a job's change to it waits for the developer.
- **Fact:** auto mode takes `autoMode` from `~/.claude/settings.json`, from managed settings and from `--settings`, and
  not from the settings of a project. `"$defaults"` in a list keeps Claude Code's own rules
  (<https://code.claude.com/docs/en/auto-mode-config>). `claude --settings '…' auto-mode config` prints what a session
  gets, and costs nothing. A rule that was passed so stood there beside the defaults, and not without the flag.
- **Limit:** the build adds no list to this project's `.kiln/kiln.json`, since the kiln in use refuses a key that it
  does not know, and would stop. The list goes there after the next install, and leaves `.kiln/coordinating.md` then.
- **Limit:** at most three paid sessions to try it, in a scratch repository.
