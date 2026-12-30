# Give one job an effort of its own

## Goals

Today kiln takes a job's effort from its agent's file alone, so each spec of a project is built at the same one: medium,
for `kiln:builder`. Work is not alike. In the project odh, one next job only deletes code, and another settles the data
structure that search, the pages and the tools of an assistant then stand on. Editing the agent's file for one job would
change it for each job that starts meanwhile, and `kiln init` writes over it.

- `kiln build menu-allergens --effort high` has that one job run at that effort. `kiln run bugs bugs/x.md --effort high`
  does so for a report that one names.
- Without the flag, all is as today.
- Whoever compares jobs later can tell from the log at which effort each ran. Nobody knows yet which effort suits a
  build, since all of ours ran at medium.

## Acceptance tests

- A job started with `--effort high` runs at it, and the board, `kiln status` and the log show that as they show the
  effort now.
- Its session has that effort each time it opens again: after its tab was closed, after a restart of the laptop, and as
  words of kiln or of the developer open it.
- `kiln build menu-allergens` again without the flag, for a new version of the spec, keeps the effort. With another one,
  the job has that from the next time its session opens, and the command says when that is.
- With `--after`, the job keeps the effort while it waits, and starts at it. The same command with only another effort
  leaves alone what the job waits for, since it would else start before the work that it needs is there.
- A word that Claude Code does not take for an effort is refused with the words that it does take. Nothing is committed
  and nothing starts.
- `kiln run bugs --effort high` without a report starts nothing, and says that the flag needs one.
- The help, the README and `plugin/agents/coordinator.md` say that this exists, in a sentence each.

## Constraints

- An effort goes with the command and not in the spec: a spec says what to build.
- Which words are efforts changes with Claude Code's releases, so `internal/claude` holds them. Today they are low,
  medium, high, xhigh and max, by `claude --help`.
- No setting for a whole project or a kind of job. The developer may want that later, and it is not part of this.
- Say nothing in the coordinator's text of which effort suits what, since nobody has measured it.
- Try it with at most one paid session, as small as one line of work.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
