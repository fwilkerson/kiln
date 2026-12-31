# A job stops at one permission prompt after another, for files of its own

A job is meant to go on without the developer. Yet its session asks them for a permission where it only clears up after
itself, waits until they come to its tab, and then asks again for nearly the same command.

## How it showed

- On 31 December, the job `bugs-a-long-conversation-hes-the-coordinator-cut` asked at least seven times within minutes
  for one command with another number in it: `cd '<its scratch folder>/exp' && rm -rf out/* && N='45000' ./exp`. The
  developer had to answer each, and in the end stopped the session and told it to stop asking.
- On 29 December, a review of the job `uncached-go` put a try with an `rm -rf` into one `bash -c '…'`. The job stood at
  the prompt until that timed out.

The sessions of jobs start in Claude Code's auto mode (`Session` in `internal/claude/claude.go`), which still asks for
some commands, such as an `rm -rf`. No text that a job, a review or an agent gets from kiln says that a prompt reaches a
person and holds the job up, nor that another way, such as a new folder for each try, needs none.

## What should happen instead

A job does not wait for the developer over what it can do in a way that asks nobody. It hears that the command is not to
be had, and goes on by another way that is safe or without it, and its report says what it left out. A prompt reaches
the developer only where the work cannot go on without them.

Nothing gets approved that Claude Code would ask about today. The question that a session puts to the developer with
AskUserQuestion still reaches them.

To the session that fixes this: do not show it with real prompts in a tab of the developer's Rex.
