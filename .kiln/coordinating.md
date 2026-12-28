# Coordinating work on kiln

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
- **`/legible` runs on every job, at xhigh.** Do not raise its price again: readable code matters more to them.
- **Say nothing where there is no news.** To them that is a waste of tokens.
- **`NOTES.md`** holds what they think of while you are away. git ignores it. Look there as you begin.
- **Refused:** a command that starts a private Rex server with `HOME` set to a scratch folder. The journeys start
  servers of their own, and those are approved.
- **Lines wrap at 120, comments too.** That fits their terminal and GoLand, and they do not want to scroll sideways.
- **No sum of costs on the board.** They may ask you what a week cost, and want it there only if they ask often.
- **Later:** rules that let agents accept some work.

## Learned by coordinators

- Before an install, run `mise run journeys` a few times, and see that no project has a job open: the new kiln may not
  read the old book. Ask `jig-c` for the gap, and turn the monitors off meanwhile. Build it in
  a clean clone, with the flags in `internal/release/build.go`. The one in use is `~/.local/bin/kiln`.
- Auto mode refused `kiln accept` for work that changed the coordinator's own text, though the notes above allow it. The
  developer then allowed that one run.
- Say in a spec how many paid sessions its build may try things with. One that did not say cost $45.
- `jig-c` coordinates jig, and `efficiency-c` leads for the developer on what sessions cost. Find both with the tool
  ListAgents. Their numbers and our trials are in `~/Library/Caches/efficiency-trial` and `~/Library/Caches/kiln-trial`.

## Open, in this order

1. Nobody has seen `C` on the board go to your tab in the Rex app. File what fails.
2. The next install, once no project has a job open. Then tell the developer that their `init.lua` needs no
   `&& exit` any more. Once it holds `deps`, tell jig-c to run `kiln init` and change its `deps-go.md`.
3. The draft `.kiln/specs/board-shows-the-task.md`, not committed, waits until the developer thought about it: they
   value what the statusline shows.
4. A place for a project's own model and effort by kind of job, since `kiln init` writes over the agents' files.
5. Ask the developer: a server that a gate leaves behind runs on, and may hold a port that the next gate needs. I would
   have kiln end it.
6. Upgrade jig here once, when it wraps long comments by itself. The report is in jig.
7. After that, the first release that jig cuts, at a checkpoint worth it. Look at its files on GitHub, and tell jig-c
   what you see.
8. Small: tasks of `mise.toml` that print on a pass, and why cached `go test` takes most of a gate. A
   session that a job tries out ends that job if it runs `kiln done`.
