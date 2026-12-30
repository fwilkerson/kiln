# A session that a job only tries out ends that job with `kiln done`

A job's session may start a second Claude Code to try its work in, such as `claude -p` in a scratch repository. If that
second session runs `kiln done <why>`, kiln takes it for the word of the job's own session: the job ends as one with
nothing to land, while its own session is still at work.

## How it was seen

In the code, and not tried yet:

- `kiln done` takes the job from `KILN_JOB` and the repository from `KILN_REPO` (`cmd/kiln/main.go`). Every program that
  the job's session starts inherits both, so this also happens from within another repository.
- `Repo.Done` passes the job on without asking which session speaks.
- `kiln hook` had the same fault until 8ed3dc2: it now takes only the session that the job knows for the job's own.

A second session has reason to run it: kiln's own texts tell a session of `kiln done`, and a trial of those texts is
just where one gets started.

## What should happen

- `kiln done` from any session but the job's own changes nothing about the job, fails, and says why.
- It still ends the job where the job's own session runs it, also after that was cleared, compacted or resumed.
