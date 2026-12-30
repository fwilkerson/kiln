# Have one named report fixed, and tell its session more

## Goals

Whoever coordinates a project decides which bugs get fixed now, and which fixes can run side by side. Today
`kiln run bugs` takes the oldest reports, two at a time, so nobody can name one. In a project with 30 reports, the
coordinator keeps the monitor off and writes a page in `.kiln/specs/` for each fix that mostly says "do what bugs/x.md
says". That starts `kiln:builder`, and never the `kiln:fixer` whose text was tried for fixes.

- `kiln run bugs bugs/x.md` starts the session that the monitor would start on that report: the same agent, prompt,
  check and reviews.
- `kiln run bugs bugs/x.md <words>` also gives the session those words with its first message. They hold what the report
  cannot, such as "ready-ticket works on the counter at the same time, so leave that to it".

## Acceptance tests

- With 5 reports and the monitor off, naming the newest starts one session, on that report alone. The monitor stays off.
- It starts at once, also where as many sessions of the monitor work as `sessions` allows. Naming three in a row starts
  three.
- Naming a report that has a job, also one that waits for an accept, starts nothing. The command says which job that is.
- Turning the monitor on afterwards starts no second session on a named report, and none beyond `sessions`.
- Naming a report whose job was dropped starts that one again, and no other that was dropped.
- Naming something that the check does not find on main, such as a report that is not committed yet, starts nothing, and
  the command says why.
- The words are in the session's first message, before it plans, and not sent after it. They still reach it where its
  tab had to be opened again before it began.
- `kiln run bugs` alone does what it did.

## Constraints

- The developer decided that a named report does not wait for a free session, since whoever names it has judged what can
  run side by side.
- It holds for each monitor with `each: line`, and a find is named by the line that its check prints. The check of any
  other monitor gives one piece of work, so there is nothing to name, and the command says so.
- `openingPrompt` in `internal/kiln/words.go` adds words to a first message already.
- `kiln help`, the README, and in `plugin/` the coordinator's text and `/kiln:bug` say that this exists, in a sentence
  each. What `plugin/agents/coordinator.md` says of work that waits for an accept is being settled apart from this, so
  leave that as it is.
- Try it with at most one paid session. `mise run journeys` costs none.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
