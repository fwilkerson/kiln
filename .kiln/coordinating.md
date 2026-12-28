# Coordinating work on kiln

What the developer decided, and what else a new coordinator of kiln could not find out.

## From the developer

- **You need not ask to accept work that you settled together**, once you read its diff. What surprises you, or goes
  beyond that, is theirs. Push and release when you judge it right. A release is built on this laptop, since GitHub's
  runners are slow and fail more.
- **Install from the checkout** when it is needed, and then close their board and open it again. A release is a
  checkpoint for others.
- **Small savings of tokens count**, since they add up. But no limit in dollars for a job: they have seen adverse
  effects.
- **Nothing moves to Sonnet** unless a trial of that kind of job shows it as good.
- **No sleeps in a fix.** kiln gives events to wait for. A long function is fine if one can read it once and understand
  it. Two to four words name a function, fewer in code that runs and more in a test.
- **A coordinator lasts for a day or an initiative**, and compacts as often as it has to. That stays at 400,000 tokens:
  200,000 felt too small to them, and trials showed no gain.
- **`NOTES.md`** holds what they think of while you are away. git ignores it. Look there as you begin.
- **Refused:** a command that starts a private Rex server with `HOME` set to a scratch folder. The journeys start
  servers of their own, and those are approved.
- **Later:** rules that let agents accept some work, and a monitor for pinned GitHub Actions.

## Learned by coordinators

- Before an install, run `mise run journeys` a few times, and see that no project has a job open: the new kiln may not
  read the old book. Ask `jig-c` for the gap, and turn the monitors off meanwhile.
- Say in a spec how many paid sessions its build may try things with. One that did not say cost $45.
- `jig-c` coordinates jig, and `efficiency-c` leads for the developer on what sessions cost. Find both with the tool
  ListAgents. Their numbers and our trials are in `~/Library/Caches/efficiency-trial` and `~/Library/Caches/kiln-trial`.

## Open, in this order

1. Two drafts, not committed, in the main checkout. `.kiln/specs/job-cost.md` is for the developer to approve.
   `.kiln/specs/board-shows-the-task.md` waits until they thought about it: they value what the statusline shows.
2. A spec to write: what kiln says as work lands is enough, so nobody reads landed work again. It keeps apart what kiln
   saw and what the session says, and tells what became of each find of a review. With it come two outputs: a layout
   with color where stdout is a terminal and `AI_AGENT` is not set, and a brief one for all else. No flag, and not
   `CLAUDECODE`, which IDE extensions set. `NO_COLOR` drops the color alone. Show the developer the look first.
3. A place for a project's own model and effort by kind of job, since `kiln init` writes over the agents' files.
4. Ask the developer: a server that a gate leaves behind runs on, and may hold a port that the next gate needs. I would
   have kiln end it.
5. The next jig brings the skill `/legible` with `jig init`. Raise jig then, and drop the copy of the skill here.
6. The first release that jig cuts, at a checkpoint worth it. Look at its files on GitHub, and tell jig-c what you see.
7. Small: tasks of `mise.toml` that print on a pass, and why cached `go test` takes most of a gate.
