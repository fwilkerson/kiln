# Have the checks say nothing where they pass

## Goals

- A check of `mise.toml` that passes prints nothing, so that what a session reads of `mise run check` is what it has to
  act on. The reason: each line of output stays in a session's context and is paid for again with each request.
- Today, a `mise run --locked check` that passes prints 12 lines: the command of each task, five lines of `oxfmt`, and
  `jig: all passed.`

## Acceptance tests

- `mise run --locked check` that passes prints at most the one line of jig. Each of its tasks alone, such as
  `mise run format:check`, prints nothing, except that `jig:check` prints that same line.
- Where a check fails, the output still names the task that failed, and has all that its tool says today. Break each
  one, and see.
- The commit hook, CI and the gate run the same checks as before.

## Constraints

- What jig prints is jig's own, in another repository. Leave it alone.
- `journeys`, `build-release` and `try-release` tell what they do, and stay as they are.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
