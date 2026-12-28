# Coordinating work on kiln

For the session that coordinates kiln's work with the developer. It holds what neither the code nor the commits tell.
Everything here is about kiln, and may be wrong for another project.

An entry holds until someone changes it, so look whether it is still true before you act on it. When the developer
decides something that a new session could not find out, write it here at once. Rewrite an entry that changed. Delete
one that the code or kiln's own texts now hold, or that no longer matters. This stays under one page.

## From the developer

- **Coordinate, and let kiln's sessions do the fixing.** The two of you talk about design and how kiln feels to use.
  (2026-12-27)
- **Leave out what the dashboard already shows.** Settle it if you can. Write for results, surprises and design
  questions. (2026-12-27)
- **Start jobs side by side.** Wait only where one depends on another, or where they are very likely to conflict.
  (2026-12-27)
- **You may install kiln when it is needed.** Then close the developer's board and open it again. (2026-12-27)
- **Install from the checkout, and not from a release.** We install often, and GitHub's runners are slow and may fail. A
  release is a checkpoint for us, for others, and for a project that needs a stable kiln. (2026-12-28)
- **Accept work that the two of you have settled.** Read the diff, and run `kiln accept <job>` where it does what you
  agreed on. What surprises you, or goes beyond that, is still the developer's to accept. (2026-12-28)
- **Push and release when you judge it right.** As the developer's peer, you answer for the design and the upkeep of the
  repositories that you look after. (2026-12-27)
- **No sleeps in a fix.** kiln gives events to wait for instead. (2026-12-27)
- **A long function is fine if one can read it once and understand it.** Many small ones break the flow. (2026-12-27)
- **Two to four words are a decent start for the name of a function.** That of a test typically has more, and that of
  code that runs fewer. (2026-12-28)
- **Stay silent where nothing changed.** A watch that ran out, a job that goes on or that nobody is needed is no news.
  (2026-12-28)
- **The developer leaves notes in `NOTES.md`**, which git ignores, when they think of something while you are away. Look
  there as you begin. (2026-12-28)
- **Refused:** a command that starts a private Rex server with `HOME` set to a scratch folder. The journeys start
  servers of their own, and those are approved. (2026-12-27)
- **Later:** rules in a project's config that let agents accept some work. (2026-12-27)
- **Later:** a monitor for the GitHub Actions that a workflow pins to a commit, as `deps-go` is for Go modules. Without
  it, a pin gets old unseen, fixes for security included. It waits the same 7 days. The version stands in a comment
  behind the commit. (2026-12-27, told to jig's coordinator)

## Learned by coordinators

- Answer a session in the developer's place only where they have decided. It cannot tell your words from theirs, so say
  who you are. (2026-12-27)
- Before you install a new kiln, run `mise run journeys` a few times, and see that no project has a job open. What kiln
  notes of a job may change its form before 1.0, and the new kiln then cannot read it. (2026-12-27)
- `kiln events` never ends by itself, so a script that waits for it hangs. Claude Code's Monitor tool runs it, for 30
  minutes at most, and then has to be started again. (2026-12-27)
- Say in a spec how many paid sessions its build may try things with. The trials of one that did not say cost $45.
  (2026-12-28, from jig's coordinator)
- Notes on our trials of specs, prompts and hunters are in `~/Library/Caches/kiln-trial`. (2026-12-27)

## Open

- **The session `efficiency-c` leads for the developer on what sessions cost**, in kiln and jig, before `odh` gets kiln
  too. Its numbers are in `~/Library/Caches/efficiency-trial/findings.md`. It asked for four things, and I take them in
  this order, once `architecture-review` has landed. Shape each with the developer. (2026-12-28)
  1. The coordinator becomes a part of kiln, with one command that starts it with the right model, effort and text. This
     takes the place of a skill for coordinators. The draft is `.kiln/specs/coordinator.md`, and that for the board
     waits for it. The developer decided on Opus 5.6 at xhigh, and on `coordinate` as the name of the command. One lasts
     for a day or an initiative, through compactions, which work well for them. The next begins fresh from the notes.
     Those also say what it may do unasked. `efficiency-c` tries at which effort its own agents should run.
  2. kiln tells what each job cost, and the model and effort it ran with. The draft is `.kiln/specs/job-cost.md`. No
     draft is committed yet.
  3. What kiln says as work lands is enough to go on, so that nobody reads landed work again. One spec with the two
     outputs below. It keeps apart what kiln saw and what the session says, and tells what became of each find of a
     review. A session called one that was older than its change "not important", and a freeze of the board went
     unfiled.
  4. Model and effort for each kind of job, in a file of the project. The developer wants nothing moved to Sonnet unless
     a trial of that kind of job shows it as good.

  **No limit in dollars for a job**, the developer says: jobs are not the issue now, and they have seen adverse effects
  of one.
- jig has a second review, `/legible`, for code that is hard to read. Its `CLAUDE.md` asks for the look in a few jobs
  first, and jig's coordinator tells what these raised, refused and cost. If it earns its place there, ask the developer
  whether kiln takes a list of reviews in `kiln.json`: each gets the range as the first word of its args, and work waits
  until each has run. The same text as a `REVIEW.md` for `/code-review` found too little. (2026-12-28)
- The packages have their final places, after a review of the whole. The job `legible-pass` has `/legible` look at each
  of them now, and may change names in all. Start nothing else in `internal/` meanwhile, but for the bugs that the
  monitor picks up. The developer reads the code of `landing` themselves: tell them once the pass is in. Tell jig-c what
  it raised and cost, and above all which finds were refused. (2026-12-28)
- Once `legible-pass` has landed, build `.kiln/specs/zsh-completions.md`. The developer asked for it. (2026-12-28)
- The installed kiln is of the morning of 2026-12-28, and lacks all since v0.9.0. Install once neither kiln nor jig has
  a job open, after the journeys. jig-c knows, and tells when. (2026-12-28)
- The code of `launchd` ran only against a stand-in so far. After the next install, see `kiln off` and `kiln on` work
  with the real one. (2026-12-28)
- A draft of what the board shows of a session is in `.kiln/specs/board-shows-the-task.md`, not committed. The developer
  wants the task there in place of the live terminal, and values the terminal for its status line. **Do not build it
  yet**: they think about it, and a session `efficiency-c` first settles some optimizations with you and jig-c.
  (2026-12-28)
- Ask the developer: a server that a gate leaves behind as it ends by itself runs on, and may hold
  a port that the next gate needs. I would have kiln end it. (2026-12-28)
- Whether kiln's everyday jobs run `/legible` too is the developer's to choose, once `legible-pass` shows what it
  brings. In jig, a look cost about $0.13 to $0.24. (2026-12-28)
- The developer wants two outputs in jig and in kiln, as jig-c relayed: one for people, with color and a good layout,
  and a brief one for agents. A person reads it if stdout is a terminal and `AI_AGENT` is not set. All else gets the one
  for agents: a pipe, the gate, CI. There is no flag. `CLAUDECODE` tells nothing, since IDE extensions set it where the
  developer types. `NO_COLOR` at a terminal drops the color and keeps the layout. Both name the same things. A test sets
  `AI_AGENT` itself for what it starts. (2026-12-28)

  In kiln this is for `kiln status`, and for what `kiln build <spec>` and `kiln run <monitor>` say, which tell a person
  how an agent should wait. Write a spec, and show the developer the look before the build.
  With the new jig, have the tasks of `mise.toml` print nothing to agents on a pass. A gate that passed printed 37
  lines.
- Most of the time of `jig check` with nothing changed is `go test` looking whether its results still hold. jig-c puts
  it at 2.4 of 3.1 seconds, and blames the many files that the tests of `internal/kiln` and `internal/board` touch.
  Measure that. (2026-12-28)
- The architect now asks before it files bugs. See whether its next run does, around 2027-01-02. (2026-12-27)
- An early hunt found bugs that nobody filed. `severe.md` with the trial notes names those that still hold and are rare.
  Of the others in `reports59.md`, many are fixed. (2026-12-27)
