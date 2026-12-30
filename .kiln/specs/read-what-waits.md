# Have a coordinator read of held work what it is held for

## Goals

A coordinator's context stays free for the conversation with the developer. Today its text has it read all of the work
that waits for an accept. In the project odh, that was a diff of 72 files, for a job that waited because of one monitor
file.

- Of work that waits for an accept, a coordinator reads the report and what changed in the files that it waits for. kiln
  names those in its note.
- It reads no more itself. Where it judges that the rest needs a look, such as by an architect, it has an agent of its
  own read that and report to it, before it accepts or advises.
- The files that work waits for stay its own to read, since a report can be wrong about them. They hold the checks and
  what sessions are told, so the gate and the reviews may pass a mistake there. In odh, a report said that
  `.golangci.yml` "changed only because paths moved", while a package had dropped out of the import lists. Reading about
  20 changed lines found it.

## Acceptance tests

- `plugin/agents/coordinator.md` says this, with the reason, in no more words than it needs. It also holds for work that
  waits for another reason and names no file, such as work of a monitor with `ask: true`: there it is the report, and an
  agent where the coordinator judges so.
- That landed work is not read again stays as it is.
- The entry on `kiln accept` in `.kiln/kiln.json` reads, word for word as the developer approved it: "Accept a job's
  work with `kiln accept <job>`, where the developer approved its spec or settled the job with the coordinator, and the
  coordinator has read its report and what changed in the files that it waits for". The other entries stay as they are.
- No other text of kiln, such as the README, still says that a coordinator reads the whole diff.

## Constraints

- The job `run-one-report` is at work on another sentence of `plugin/agents/coordinator.md`. Leave what it says of bug
  reports and of `kiln run` to that job.
- Change texts alone, and no code. Try it with no paid session.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
