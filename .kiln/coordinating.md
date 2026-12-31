# Coordinating work on kiln

## From the developer

- **What surprises you in settled work**, or goes beyond it, is theirs. A release is built on this laptop, since
  GitHub's runners are slow and fail more.
- **Install from the checkout** when it is needed. A release is a checkpoint for others.
- **Small savings of tokens count**. But no limit for a job, in dollars or in paid sessions: they have seen adverse
  effects, and the $45 that led to one was a bad estimate.
- **Nothing moves to Sonnet** unless a trial of that kind of job shows it as good.
- **No sleeps in a fix.** kiln gives events to wait for. A long function is fine if one can read it once and understand
  it. Two to four words name a function, fewer in code that runs and more in a test.
- **A coordinator lasts for a day or an initiative**, and compacts at 400,000 tokens: 200,000 felt too small to them,
  and trials showed no gain.
- **`/legible` runs on every job, at xhigh.** Do not raise its price again: readable code matters more to them.
- **`NOTES.md`** holds what they think of while you are away. git ignores it. Look there as you begin.
- **Refused:** a command that starts a private Rex server with `HOME` set to a scratch folder. Also to
  keep a kiln under trial out of their Rex, which helps sessions test.
- **Lines wrap at 120, comments too.** They do not want to scroll sideways.
- **No sum of costs on the board**, unless they ask you often what a week cost. No key there shows the terminal of a
  job at work either: they doubt that they need to chat with one, and will see.
- **Note good and bad behavior of sessions** in `RETRO.md` as you see it. They look for patterns there
  weekly, and want no trial of what our rules bring about.
- **Each behavior is proved by the cheapest test that can**, neither above nor below where it lives. They like a fix
  with a check for its whole class.
- **Reports stay flat in `bugs/`.** The monitor also reads folders below it, and they want no fix for that now.
- **Agents have to act without the developer's time** to be worth their cost. So they believe in monitors and fixers,
  and look at times in a retro how that goes. `RETRO.md` says for what.
- **What every coordinator needs goes into kiln's texts**, and not into the notes of each project.
- **Never repeat a question.** Their mod `questions`, in `~/.claude/mods`, queues them for each coordinator. kiln's text
  still says to ask once, for projects without it.
- **Keys on the board follow bat and delta**, and `e` is for files, since kiln is newer than their habits. No key may
  take one that scrolls. No `ctrl`: they prefer `cmd`, of which Rex keeps some for itself. They do not use nvim.

## Learned by coordinators

- Before an install, run `mise run journeys` a few times, and see that no project has a job open: the new kiln may not
  read the old book. Ask `jig-c` and `odh-c` for the gap, with their monitors off, and tell them once it is in. Build
  in a clean clone, with the flags in `internal/release/build.go`, to `~/.local/bin/kiln`. Then each project needs
  `kiln init`, committed there once the developer agrees, and they restart its coordinator.
- `efficiency-c` leads on what sessions cost. Its numbers and our trials are in `~/Library/Caches/efficiency-trial` and
  `~/Library/Caches/kiln-trial`.

## Open, in this order

1. An install, for which `kiln status` asks. Ask `odh-c` first whether its gate keeps a server for the next one, since
   kiln then ends it.
2. A release, which has no date yet.
3. Tell `jig-c`, once it runs, to drop the limit on paid sessions from its notes, as `odh-c` did. Later, tell it how the
   first release that its jig cuts here looks on GitHub. kiln keeps `internal/githooks/elsewhere`, since jig does not
   take it.
4. `odh-c` tells what odh's monitor `acceptance` finds and costs. Then ask whether kiln should ship one.
