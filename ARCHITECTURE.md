# Architecture

This page is for whoever changes kiln's code, or judges its shape. It holds what the code cannot say: where things go,
what is meant to last, what is meant to change, and what is left out on purpose. Where the page and the code disagree,
either may be wrong.

kiln takes work that a developer approved to main, and calls them only when it needs them.

## Where things go

A package has one subject, and earns its place in one of three ways:

- **It guards rules.** Only its own code changes what they protect: `job`, `coordinator`, `cost`.
- **It changes with someone else's releases**: `claude`, `delta`, `rex`.
- **A reader looks for it there**: all others, such as `landing`, `git` and `settings`.

Rules take facts and return decisions. They run nothing and read nothing. A package exports what callers need to report
or ask, and no way to set what a rule protects. Someone new should guess from `ls internal` where a change goes. If they
guess wrong, fix the name or the split.

Where two packages need the same thing, ask first who owns it, and move it there. Do not export it, or pass it along,
only because that is the smaller change. kiln began as a quick prototype that proved itself, so a refactoring that gives
a thing its right owner is worth its price.

A name is the known term where there is one, or else the word that users see. One from the potter's craft is for what
has neither.

| Package       | Its subject                                                                                          |
|---------------|------------------------------------------------------------------------------------------------------|
| `job`         | the rules: what a job is, whom it waits for, what may land                                           |
| `coordinator` | the rules of a coordinator: which session is it, and which words of the developer its notes may lack |
| `cost`        | the rules of what sessions cost: what is new in the total that one tells, and what it went to        |
| `landing`     | the way from the end of a turn to main. It speaks to no session, and returns what to tell it         |
| `git`         | commits, merges and worktrees. It knows no job                                                       |
| `book`        | what kiln keeps on disk, and its locks                                                               |
| `settings`    | what the project tells kiln: `kiln.json`, its monitors, and where its specs and reports are          |
| `monitor`     | when a monitor looks, what work its check finds, and what of that gets a session                     |
| `deps`        | what a project depends on that is out of date, for the monitor of that name                          |
| `uncached`    | which Go packages have tests that run again in each checkout, for the monitor `uncached-go`          |
| `shell`       | running the project's commands, and ending all that they started                                     |
| `report`      | the parts of what a session reports: what it left, changed, filed and fixed                          |
| `launchd`     | when macOS runs kiln                                                                                 |
| `claude`      | what Claude Code sends, draws and takes                                                              |
| `delta`       | having delta draw changed lines, as the developer set it up for git                                  |
| `rex`         | how tabs open, close and tell their state                                                            |
| `kiln`        | what one can ask of kiln, with about a method per command: sessions, tabs, the look of a monitor     |
| `board`       | the screen of `kiln`, and what `kiln status` prints                                                  |
| `plain`       | text that is safe to show: colors at most, no hidden characters, quoted in Markdown                  |
| `coprocess`   | one program that keeps running and answers many requests, for `git` and `rex`                        |
| `await`       | how a test waits for what another process does. Nothing of it is in kiln                             |
| `fixture`     | folders that tests share, so that git does not make a repository for each. Nothing of it is in kiln  |
| `githooks`    | what git's hooks run in this repository, and its tests. Nothing of it is in kiln                     |
| `journeys`    | the program that takes kiln through its main journeys in the real Rex and Claude Code                |
| `release`     | the program that builds the files of a release, and tries one that is out                            |

## What lasts

These rules are kiln's own, and stand in kiln's own words: job, spec, monitor, landing.

- What has to be true before main moves, and that a model's word is never enough for it.
- Whom a job waits for, and what an accept covers.
- That no work is lost, whenever a session, a tab or kiln itself is cut off.

They change when the developer changes their mind about kiln, and not when a tool that kiln uses has a release.

## What changes with others

| What                                      | Where                       | May change with                     |
|-------------------------------------------|-----------------------------|-------------------------------------|
| What Claude Code sends, draws and takes   | `internal/claude`           | each of its releases                |
| How tabs open, close and tell their state | `internal/rex`              | each of its releases                |
| What delta takes and prints               | `internal/delta`            | its releases                        |
| What a session is told                    | `plugin/`                   | each model. A better one needs less |
| What go, mise and GitHub say of versions  | `internal/deps`             | mise most of all                    |
| What go test prints for each package      | `internal/uncached`         | hardly ever                         |
| When macOS runs kiln                      | `internal/launchd`          | hardly ever                         |

Each of these turns the other's words into kiln's, so that a release changes one place. Only `plugin/hooks/hooks.json`
and `plugin/monitors/monitors.json` have to use Claude Code's own words as well, since Claude Code reads them.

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
  for that one, as a session does for its hook, another does the rest and ends as well. `kiln news` runs for as long as
  the session of a coordinator, which starts and ends it.
- **A board fed by events.** It looks at everything anew each second, so nothing that it missed can leave it wrong.
- **Other terminals and other agents.** The packages for Rex and Claude Code keep their changes out. They do not make
  either replaceable.
- **A stand-in for git in the tests.** What went wrong in landings was what git does on a reset, a rebase or a merge,
  and a stand-in would have hidden that.
- **A push, or a pull request.** kiln ends at the local main.
