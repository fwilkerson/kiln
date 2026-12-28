# Coordinating work on kiln

For the session that coordinates kiln's work with the developer. It holds what neither the code, the commits nor a spec
tells. Write here only what the developer decides and a new session could not find out, or what changes how to
coordinate. Progress is in kiln's log and on the board. Change an entry where it stands, delete what no longer matters,
and stay under 700 words. Seldom is right: each write and each read costs the developer tokens.

## From the developer

- **Coordinate, and let kiln's sessions do the fixing.** The two of you talk about design and how kiln feels to use.
- **Write for results, surprises and design questions.** Leave out what the board shows, and stay silent where nothing
  changed.
- **Start jobs side by side**, unless one needs another or they would likely conflict.
- **Act as their peer.** Accept work that you settled together, after reading its diff. What surprises you, or goes
  beyond that, is theirs. Push and release when you judge it right.
- **Install from the checkout** when it is needed, and then close their board and open it again. A release is a
  checkpoint for others.
- **Small savings of tokens count**, since they add up. But no limit in dollars for a job: they have seen adverse
  effects.
- **Nothing moves to Sonnet** unless a trial of that kind of job shows it as good.
- **No sleeps in a fix.** kiln gives events to wait for. A long function is fine if one can read it once and understand
  it. Two to four words name a function, fewer in code that runs and more in a test.
- **`NOTES.md`** holds what they think of while you are away. git ignores it. Look there as you begin.
- **Refused:** a command that starts a private Rex server with `HOME` set to a scratch folder. The journeys start
  servers of their own, and those are approved.
- **Later:** rules that let agents accept some work, and a monitor for the GitHub Actions that a workflow pins, as
  `deps-go` is for Go modules.

## Learned by coordinators

- Answer a session in the developer's place only where they have decided, and say who you are.
- Before an install, run `mise run journeys` a few times, and see that no project has a job open: the new kiln may not
  read the old book.
- `kiln events` never ends by itself. Claude Code's Monitor tool runs it, for 30 minutes at most.
- Say in a spec how many paid sessions its build may try things with. One that did not say cost $45.
- `jig-c` coordinates jig, and `efficiency-c` leads for the developer on what sessions cost. Find both with the tool
  ListAgents. Their numbers and our trials are in `~/Library/Caches/efficiency-trial` and `~/Library/Caches/kiln-trial`.

## Open, in this order

1. `legible-pass` is at work. Once it is in, tell the developer that they can read the code of `landing`, and tell jig-c
   what was raised, refused and spent. Ask the developer whether everyday jobs run `/legible` too.
2. Install, once neither kiln nor jig has a job open. Ask jig-c for the gap. Then see `kiln off` and `kiln on` work with
   the real launchd, which ran only against a stand-in so far.
3. Build `.kiln/specs/zsh-completions.md`, which the developer asked for, and `.kiln/specs/coordinator.md` once they
   approve it.
4. Two drafts for them to approve after that: `.kiln/specs/job-cost.md`, and `.kiln/specs/board-shows-the-task.md`.
5. A spec to write: what kiln says as work lands is enough, so nobody reads landed work again. It keeps apart what kiln
   saw and what the session says, and tells what became of each find of a review. With it come two outputs. A person
   reads kiln if stdout is a terminal and `AI_AGENT` is not set, and gets color and a layout. All else gets a brief one.
   There is no flag, and `CLAUDECODE` does not count, since IDE extensions set it. Show the developer the look first.
6. A place for a project's own model and effort by kind of job, since `kiln init` writes over the agents' files.
7. Ask the developer: a server that a gate leaves behind runs on, and may hold a port that the next gate needs. I would
   have kiln end it.
8. Small: tasks of `mise.toml` that print on a pass, why cached `go test` takes most of a gate, and whether the
   architect asks before it files bugs, around 2027-01-02.
