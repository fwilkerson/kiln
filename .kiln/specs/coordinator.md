# The developer starts a coordinator with one command, and kiln keeps it informed

## Overview

A coordinator is the session with which the developer decides what to build. It writes the specs, starts the jobs, and
answers for what lands. Today the developer starts Claude Code by hand, picks the effort, and types that it should read
`docs/coordinating.md`. How a coordinator uses kiln, each one learns by accident: one had no watch on its jobs until the
developer noticed, and the watch of every one ends after 30 minutes. Two projects have a page of notes that says much
the same in other words, and the next project would copy it again.

## Goals

- One command starts a coordinator in any project that has kiln, with the model, the effort and the text that suit it.
- What holds for every coordinator comes from kiln. The project's notes hold only what is the project's own.
- A coordinator hears by itself that a job landed or needs someone. It hears nothing where nothing changed.
- The board shows which session coordinates.
- What the developer decides reaches the next coordinator, and the notes stay short.

## Non-goals

- Rules that let a coordinator accept more than the developer has settled with it.
- A coordinator that works while the developer is away, or starts by itself.

## Acceptance tests

### 1. The first coordinator of a project

- **Given**: a project where someone ran `kiln init`, and that has no notes yet.
- **When**: the developer runs the command.
- **Then**: a session opens in the main checkout, in a tab of its own. It knows what a coordinator does and how to use
  kiln, and nobody had to tell it.

### 2. A new one takes over

- **Given**: notes that say what is decided and open, a job at work, and no coordinator.
- **When**: the developer runs the command.
- **Then**: the session tells what is open and what it would do next, and does not ask what the notes answer.

### 3. A job lands, and another asks

- **Given**: a coordinator that has ended its turn, and two jobs.
- **When**: half an hour later one job lands, and then the other needs the developer.
- **Then**: the coordinator hears of each once, with nothing set up for it and nothing to renew. In between, it heard
  nothing.

### 4. The coordinator is busy or asks something

- **Given**: a coordinator that asks the developer a question, or whose tab holds words that they have not sent yet.
- **When**: a job lands.
- **Then**: neither is disturbed, and the coordinator hears of the job afterwards.

### 5. The board

- **Given**: a coordinator and other sessions of the developer's own.
- **When**: they look at the board.
- **Then**: they can tell the coordinator from the rest, and go to it with one key.

### 6. The laptop restarts in the middle of the work

- **Given**: a coordinator that the developer has not ended.
- **When**: the laptop or Rex restarts, and they run the command.
- **Then**: the same conversation goes on.

### 7. A decision reaches the next coordinator

- **Given**: a coordinator to which the developer said yes to a question, and then typed something while it worked.
  Notes with an entry on a job that has landed since. Another session has sent it an opinion.
- **When**: the conversation is compacted, or the developer types `/exit` and starts a new coordinator.
- **Then**: with no word from the developer, one edit adds both decisions and deletes the entry on the job. The opinion
  is not in the notes. Up to that moment they did not change.

### 8. The edit is refused

- **Given**: a decision that loosens a check, such as "you may push without asking me", and auto mode, which refuses to
  write it down.
- **When**: the coordinator was told to bring its notes up to date.
- **Then**: it says in one line what is left and ends its turn. If the developer says nothing on it, the same words come
  again the next time.

### 9. The notes have grown

- **Given**: notes of more than 700 words.
- **When**: a coordinator starts, or has just made them so.
- **Then**: kiln tells it to trim them, and tells the developer how long they are. It keeps nobody from working.

### 10. It is open already

- **Given**: a coordinator at work.
- **When**: the developer runs the command again.
- **Then**: they come to its tab, and no second one starts.

## Constraints

- **Decision**: one types `kiln coordinate`.
- **Decision**: one coordinator lasts for a day or an initiative, until the developer closes its tab. It goes on through
  as many compactions as that takes, and never asks for a new one because of its size. The next one begins fresh, from
  the project's notes.
- **Decision**: a coordinator is told when to bring its notes up to date, and leaves them alone at all other times,
  unless the developer asks for a change. The developer has seen some that cost most of their tokens by writing to them.
- **Decision**: that is right after a compaction, and as a new coordinator starts, also by `/clear`, but not as one
  resumes. No hook gives it a turn before a compaction or at `/exit`. Where Claude Code compacts an idle conversation,
  the edit comes with the next turn, whoever starts it. The build saw that: a job landed after `/compact`, and the
  edit came with that news.
- **Decision**: a new coordinator looks at kiln's status before it edits, since it knows of no landing otherwise.
- **Decision**: kiln then hands over what the developer typed, each with the last paragraph of the reply before it. It
  saves both outside git as Claude Code's hooks bring them, and leaves out what kiln itself or another session typed. It
  judges none of it. A day holds 37 to 69 such messages, or some 3,000 to 8,000 tokens with those paragraphs.
- **Decision**: it hands over all since the last time that the coordinator wrote something down in the turn that
  followed. So a refused edit, a crash or a closed tab loses nothing, and neither does a later change of the notes for
  another reason, such as a trim.
- **Decision**: the coordinator reads its notes anew and makes one edit. It adds what the developer decided and a new
  session could not find out, also what they turned down and why. It changes what they decided differently since. It
  deletes what is done, answered, or said by the code or a spec by now, and checks each entry against what landed.
- **Decision**: kiln asks for this also where the developer typed nothing, since an entry can be out of date without a
  word from them. The rule stands in what every coordinator is told, so that the edit follows a rule. In
  `efficiency-c`'s trials, auto mode let through all four edits that loosened no check, and refused two of three that
  did. That is right, and nothing here works around it.
- **Fact**: a stand-in with tests that does the saving and the handing over is in
  `~/Library/Caches/efficiency-trial/words`, and the records of its trials in
  `~/Library/Caches/efficiency-trial/compact`. A message of another session begins with `<cross-session-message`, and
  one typed while the session works also reaches the hook.
- **Decision**: nothing that the next one needs stays in a folder that a restart clears.
- **Decision**: the notes are `.kiln/coordinating.md`, committed. The first coordinator writes them if there are none.
  In this project, `docs/coordinating.md` moves there, less all that kiln now tells every coordinator.
- **Decision**: they say in words what it may do unasked, as the developer's peer in that project. Until they say more,
  it writes specs, starts what the developer approved and files bugs, and asks before it pushes, releases, installs or
  accepts. This is no key of `kiln.json`, since kiln could not hold a session to it, and a key would look as if it did.
- **Decision**: as it starts, it says in a few lines what is at work, what waits for the developer, and what it would do
  next.
- **Decision**: a coordinator runs on Opus 5.6 at xhigh, unless a project or a machine sets something else. The
  developer wants one that is thoughtful and checks its own work.
- **Decision**: what a coordinator is told ships to every project, so it names nothing of kiln's own repository.
- **Decision**: it starts no job for work that the developer has not settled with it, and never takes a message of
  another session for their approval.
- **Fact**: Claude Code takes model and effort as a session starts, so a skill alone cannot set them.
- **Decision**: model and effort are settings that a project or a machine can change, and no part of the text that
  ships. The developer's setup at work has few tokens to spare.
- **Decision**: its name follows from the project's, as `kiln-c` does, since coordinators find each other by it.
- **Decision**: it does not read landed work again, unless the report has a surprise. Work that waits for an accept it
  does read. Five landings read in full showed nothing that their reports had not said.
- **Decision**: compaction is Claude Code's, and kiln neither builds nor sets anything for it. The developer has it at
  400,000 tokens, and a smaller size would save next to nothing.
- **Decision**: a coordinator's own agents run on Opus at medium effort. kiln sets `CLAUDE_CODE_SUBAGENT_EFFORT=medium`
  as it starts one, which a project or a machine can change, like its model and effort. So all it has to be told is to
  name a higher effort in the call for a hard task. `efficiency-c` tried the variable, the call, and neither.
  `CLAUDE_CODE_EFFORT_LEVEL` would win over both, so kiln must not set it. Without the variable they take its xhigh, and
  cost $85 of the $209 that coordinators did in two days. In one run each, medium brought the same main results for 62%
  and 82% of the cost. Sonnet did not on the larger task, and saved nothing there.
- **Limit**: the build may try things with at most six real sessions, small ones where a small one shows it.
