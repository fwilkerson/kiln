# Architecture

This page is for whoever judges the shape of kiln's code. It holds what the code cannot say: what is meant to last, what
is meant to change, and what is left out on purpose. Where the page and the code disagree, either may be wrong.

kiln takes work that a developer approved to main, and calls them only when it needs them.

## What lasts

These rules are kiln's own, and `internal/kiln` holds them in kiln's own words: job, spec, monitor, landing.

- What has to be true before main moves, and that a model's word is never enough for it.
- Whom a job waits for, and what an accept covers.
- That no work is lost, whenever a session, a tab or kiln itself is cut off.

They change when the developer changes their mind about kiln, and not when a tool that kiln uses has a release.

## What changes with others

| What                                      | Where                       | May change with                     |
|-------------------------------------------|-----------------------------|-------------------------------------|
| What Claude Code sends, draws and takes   | `internal/claude`           | each of its releases                |
| How tabs open, close and tell their state | `internal/rex`              | each of its releases                |
| What a session is told                    | `plugin/`                   | each model. A better one needs less |
| When macOS runs kiln                      | `internal/kiln/schedule.go` | hardly ever                         |

Each of these turns the other's words into kiln's, so that a release changes one place. Only `plugin/hooks/hooks.json`
has to name Claude Code's events and tools as well, since Claude Code reads it. git has no such place. It changes
little, and a landing is made of what git does.

## Boundaries

- **kiln and the project**: the project says what passing means, in its gate. kiln sees to it that nothing lands
  without.
- **kiln and the session**: the worktree is the session's. kiln takes only what is committed there, and works on it in a
  checkout of its own.
- **Code and judgment**: what must hold is code. What takes judgment goes to a session, in as few words as it needs.
- **The rules and the board**: the board shows and asks. Whether a job waits, may land or is over, it hears from
  `internal/kiln`, as do `kiln status`, `kiln events` and Rex.

## Left out on purpose

- **A service that keeps running.** Each kiln process reads what is on disk, does its part and ends. Where someone waits
  for that one, as a session does for its hook, another does the rest and ends as well.
- **A board fed by events.** It looks at everything anew each second, so nothing that it missed can leave it wrong.
- **Other terminals and other agents.** The packages for Rex and Claude Code keep their changes out. They do not make
  either replaceable.
- **A push, or a pull request.** kiln ends at the local main.
- **A home of its own for what the commit hook repairs.** The job `fix` in `lefthook.yml` is a program in shell, and it
  has broken more than once. jig, the shared setup for the developer's Go projects, takes over the commit hook. Look
  again if kiln still has a hook of its own after that.
