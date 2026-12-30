# Have a coordinator think about what to build, and hand off the rest

## Goals

The developer finds that coordinators try to do too much. They want a coordinator's reasoning on two things: taking in
what comes from them, from finished jobs and from its own agents, and writing good specs and tasks from it. Its text in
`plugin/agents/coordinator.md` hands building and fixing to sessions, and says nothing of the rest.

- **Research, measuring and analysis go to an agent of its own**, which returns what the coordinator needs to decide. In
  the project odh, a coordinator searched 130 transcripts of sessions by hand, to learn how agents edit.
- **Each question is asked once.** The coordinator keeps those that are open, and does not repeat them in later
  messages. When the developer is back, or asks for them, they get one short list. In odh, 31 turns of a night when
  nobody was there cost $62.59, and brought 21 long messages, most of them the same open questions. The developer said
  of another coordinator that the transcript moves faster than they can read, and that it repeats the same thing over
  and over.
- **While the developer is away**, a coordinator goes on with what is settled and says little: what landed as expected
  needs no message.

## Acceptance tests

- The text says these three, with their reasons, and what a coordinator's reasoning is for. It is no longer than it has
  to be, and where it can lose a sentence that says the same, it does.
- What it says of approvals, accepts, the notes and `kiln help` holds as before.
- Nothing else in `plugin/` or the README says the opposite.

## Constraints

- Claude Code itself tells a session, with each background event, to end what it writes by asking again for any open
  decision, in full. So the text has to name the action that it wants left out, and why, or a coordinator follows that
  reminder.
- What a small look is, such as one command or one file, stays with the coordinator to judge. An agent for that would
  cost more than it saves.
- The job `run-one-report` is at work on a sentence of the same file, on bug reports and `kiln run`. Leave that to it.
- Change texts alone, and no code. A queue for questions is being looked at elsewhere, and which landings wake a
  coordinator gets a spec of its own.
- Try it with at most one paid session.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
