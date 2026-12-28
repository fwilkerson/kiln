# A Claude Code that a job's session tries out takes the job over, and the job's own work is then ignored

A session that kiln started often starts another Claude Code, to try what it builds. That one inherits `KILN_JOB` and
`KILN_REPO`, so its hooks reach kiln for the same job. `fromOwnSession` in `internal/kiln/hook.go` lets its first start
pass by, but takes each start that is not new for the job's own: after `/clear`, after a compaction, and with
`--resume`.

## How it showed

On 2026-12-28 the session of the job `coordinator` tried its work in a scratch repository, in a Rex server of its own:

1. A trial session there was cleared, compacted or resumed. The book then held its ID,
   `183596af-59ff-4206-9d36-abb71491beeb`, and no longer `06f04e1f-f58f-4039-84ed-13984cecf145`, which is the job's.
2. Someone typed `/exit` in the trial. The job was `stuck` with "its session was closed", and the board said that it
   waits for the developer.
3. The job's own session went on with its work all the while. kiln would have ignored the end of its turn, so its work
   would never have landed, and nothing would have said why.

A coordinator set the ID right by hand.

## What should happen

Whatever a trial session does, also `/clear`, a compaction, a resume or an exit, changes nothing about the job that its
starter works on. A job's own session is still known after its own `/clear`, which gives it a new ID.
