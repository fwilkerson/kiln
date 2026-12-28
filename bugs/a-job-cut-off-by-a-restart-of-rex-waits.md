# A job that a restart of Rex cuts off waits for the developer, and does not go on

kiln means to go on by itself with a session that was at work when Rex or the laptop restarted (`Repo.revive`). But Rex
brings back the tab, under the same block ID, and runs `claude --resume <session>` in it by itself. So the tab is there,
kiln leaves the job alone, and the resumed session sits at an empty input.

## How it was seen

On 2026-12-28, with Claude Code 2.1.358, in a Rex server of its own with an empty config and a scratch repository:

1. `kiln run` started a job, and `kiln say` gave it a long answer to write. `kiln status` said `working, at work`.
2. In the middle of that turn, `rex server stop`, and then `rex server run` with the same `--state-dir`.
3. The tab had the same block ID, with `claude --resume <id> --permission-mode auto --name steps` in it, idle.
4. `kiln status` said `working, waits on you: its session stopped`, also after two runs of `kiln tick`.

Rex starts that program without the command that kiln gave the tab, and keeps only the variables passed with `--env`. So
what `claude.InTab` sets is gone as well: the resumed session had `KILN_JOB` but no `KILN_BLOCK`. By the code, it also
has `REX_BLOCK` again, by which Rex's own hook has a session rename the developer's Rex session, and a session that
breaks off no longer tells kiln with `Died`.

## What should happen

A job that was cut off in the middle of a turn goes on by itself after the restart, whoever brought its tab back. Its
session is set up as one that kiln started.
