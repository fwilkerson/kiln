# Coordinating work on kiln

## From the developer

- **What you may do unasked** is listed in `.kiln/kiln.json`, for coordinators only. What surprises you in settled work,
  or goes beyond it, is theirs. A release is built on this laptop, since GitHub's runners are slow and fail more.
- **Install from the checkout** when it is needed, and then close their board and open it again. A release is a
  checkpoint for others.
- **Small savings of tokens count**. But no limit in dollars for a job: they have seen adverse
  effects.
- **Nothing moves to Sonnet** unless a trial of that kind of job shows it as good.
- **No sleeps in a fix.** kiln gives events to wait for. A long function is fine if one can read it once and understand
  it. Two to four words name a function, fewer in code that runs and more in a test.
- **A coordinator lasts for a day or an initiative**, and compacts at 400,000 tokens: 200,000 felt too small to them,
  and trials showed no gain.
- **`/legible` runs on every job, at xhigh.** Do not raise its price again: readable code matters more to them.
- **Say nothing where there is no news.**
- **`NOTES.md`** holds what they think of while you are away. git ignores it. Look there as you begin.
- **Refused:** a command that starts a private Rex server with `HOME` set to a scratch folder. The journeys start
  servers of their own, and those are approved.
- **Lines wrap at 120, comments too.** They do not want to scroll sideways.
- **No sum of costs on the board**, unless they ask you often what a week cost.
- **Later:** rules that let agents accept some work.
- **Keys on the board follow bat and delta**, and `e` is for files, since kiln is newer than their habits. No `ctrl`.
  They do not use nvim.

## Learned by coordinators

- Before an install, run `mise run journeys` a few times, and see that no project has a job open: the new kiln may not
  read the old book. Ask `jig-c` for the gap, and turn the monitors off. Build in a clean clone, with the flags in
  `internal/release/build.go`, to `~/.local/bin/kiln`.
- Say in a spec how many paid sessions its build may try things with. One that did not say cost $45.
- `jig-c` coordinates jig, and `efficiency-c` leads for the developer on what sessions cost. ListAgents finds both.
  Their numbers and our trials are in `~/Library/Caches/efficiency-trial` and `~/Library/Caches/kiln-trial`.

## Open, in this order

1. `board-diff` is being built: the diff with a panel of files, for landed jobs too. The next install brings it to them.
2. Ask the developer whether `C` on the board goes to your tab in the Rex app, and tell them that their `init.lua` needs
   no `&& exit`.
3. The draft `.kiln/specs/board-shows-the-task.md`, not committed, waits for their thoughts: they value what the
   statusline shows.
4. A place for a project's own model and effort by kind of job, since `kiln init` writes over the agents' files.
5. Ask them whether kiln should end a server that a gate leaves behind, which may hold a port. I would.
6. Upgrade jig here to v0.8.0 once the open jobs landed. Tell jig-c how the first release it cuts looks on GitHub.
7. Small: tasks of `mise.toml` that print on a pass, and why cached `go test` takes most of a gate. A session that a job
   tries out ends that job if it runs `kiln done`.
