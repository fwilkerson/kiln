# What kiln says as work lands is enough

## Overview

As a job lands, kiln passes on one text: the report of its session. That runs to some 350 words, and mixes what the
session claims with what kiln knows for sure. So coordinators read landed work again to be certain, which cost much and
found nothing: five landings read in full had nothing that their reports had not said. Afterwards, whoever sees a
landing knows in a few lines what kiln saw itself, what the session says, and what was left open.

## Goals

- Whoever sees a landing can tell what kiln saw from what the session says.
- What was left open comes first in what the session says, with the reason. So does what the session could not show to
  work, and where it built something other than the spec says.
- One learns what became of each find of a review: fixed, filed as a bug, or left.
- The developer gets a layout with color at their terminal, and an agent gets the same in fewer words.
- Nothing of the session's report is lost.

## Non-goals

- A check of what the session claims. kiln shows it as the session's word.
- A flag that picks the form of the output.
- Another form for the other lines of `kiln events`, or for `--json`, which goes on to hold the whole report.

## The look

The developer approved both on 28 December 2026. They show a real landing. At a terminal, with the state in green, what
was left in yellow, and what matters less dimmed:

```text
✓ landed  bugs-guarded-files-land-symlink-by-another-path  10m  $2.59

  Work that changes a file behind a guarded symlink now waits for you, by whatever path the symlink reaches it.

  KILN SAW
  gate      passed on main as it is now, in 39s
  reviews   legible, then code-review medium. The last 2 commits came after both
  change    4 commits, 6 files, +280 −113
            internal/settings, internal/board, internal/git, bugs

  THE SESSION SAYS
  left      A folder on a symlink's way that macOS denies kiln: the work behind it still lands unseen.
            Why: stopping there would block every landing over one symlink to a private folder. (code-review)
  left      A guarded symlink to a folder outside the repository: symlinks there that lead back in are not followed.
            Why: that folder could be your whole home directory.
  filed     bugs/guarded-files-with-an-accented-name-land-unseen.md (code-review)
  fixed     A symlink on another branch overrode what main holds, in two ways. (code-review, 2)
  fixed     Symlinks that git ignores were missed inside a guarded folder. (code-review)
  fixed     Three names in ask.go did not say what they are. (legible, 3)
  tried     New cases for the reported paths failed before the fix, and pass now.

  The board shows the whole report
```

For an agent:

```text
bugs-guarded-files-land-symlink-by-another-path landed: Work that changes a file behind a guarded symlink now waits for you, by whatever path the symlink reaches it.
  kiln saw: gate passed; legible and code-review medium ran, and the last 2 commits came after both; 5af384c..7b4bc58, 6 files +280 -113; 10m, $2.59
  session says: 8 finds: 6 fixed, 1 filed, 1 left
  left (code-review): a folder on a symlink's way that macOS denies kiln: the work behind it still lands unseen. Why: stopping there would block every landing over one symlink to a private folder
  left: a guarded symlink to a folder outside the repository: symlinks there that lead back in are not followed. Why: that folder could be your whole home directory
  filed (code-review): bugs/guarded-files-with-an-accented-name-land-unseen.md
  the whole report is in .git/kiln/log.jsonl
```

Neither look has a job that departed from its spec. Such a line stands right after those that were left, as here, and an
agent gets it in full too:

```text
  left      Not shown: the real steps on GitHub, which wait for CI and publish. The first real release shows those.
  changed   Test 2 of the spec: the try also gets kiln by `go install`.
            Why: the README names both ways.
```

The build added these, in the same looks:

- `clean` stands after `fixed`, for a review that found nothing. An agent reads that each review found nothing, where no
  line tells of a find.
- `not said` comes first and in yellow, where a review ran and no line of the report tells what it found.
- `says` stands for each paragraph of a report that has none of these lines, up to 1500 letters in all.
- Work that waits begins with `? waits` and why, and a job with nothing to land with `✓ done` and why. An agent reads
  "waits for the developer to look at its work" and "ended with nothing to land" there.
- What a session says after `kiln done` goes to the log beside the reason that it gave there. It was lost before.
- A line for an agent goes on in the next one after 390 letters, since Claude Code cuts a line at 500 also in the
  Monitor tool.
- A first sentence that holds the head of one of the two parts stands under `says`, and not above both parts.

## Acceptance tests

### 1. The developer waits for a job

- **Given**: a job whose reviews found something, of which its session fixed one part, filed one and left one.
- **When**: it lands while the developer runs `kiln wait` or `kiln events` in a terminal.
- **Then**: they see it as in the first look above.

### 2. An agent does

- **Given**: the same job.
- **When**: an agent runs either command, a program reads its output through a pipe, or the coordinator hears of the
  landing by itself.
- **Then**: they get it as in the second look: the number of finds that were fixed, and each that was left or filed in
  full.

### 3. No color

- **Given**: a terminal where `NO_COLOR` is set.
- **When**: the developer runs either command there.
- **Then**: they see the same layout without color.

### 4. The board

- **Given**: a job that landed.
- **When**: the developer opens its report on the board.
- **Then**: the same parts stand at its top, and the whole report of the session follows.

### 5. The session claims what is not so

- **Given**: a session whose report says that the gate passed and that no commit came after the reviews, and that copies
  the form of kiln's own part. In truth two commits did.
- **When**: its work lands.
- **Then**: kiln's part tells of the two commits, and nobody can take what the session wrote for kiln's part.

### 6. Nothing came after the reviews, or there was none

- **Given**: a job whose last review covers every commit, and one of a monitor with `review: false`.
- **When**: each lands.
- **Then**: kiln says that the reviews saw all of the first, and that nobody reviewed the second.

### 7. A report that lacks the parts

- **Given**: a session that ends with one sentence, or with a report in a form of its own, though a review found
  something.
- **When**: its work lands.
- **Then**: it lands all the same. Whoever sees the landing reads what the session wrote, and that it does not say what
  became of the finds.

### 8. The job goes on after it landed

- **Given**: a job that landed, and whose session the developer then told more.
- **When**: that work lands too.
- **Then**: kiln tells of the commits, the reviews and the finds of this landing alone. The time and the cost are those
  of the whole job.

### 9. Work that was sent back

- **Given**: a session that reported what it fixed, filed and left, and whose work kiln then sent back, as after a gate
  that failed.
- **When**: the work lands after a last message that tells only of the repair.
- **Then**: what the session fixed, filed and left still stands there, under the first sentence of the first report
  with such lines, or else of the longest one, since that tells what the work does. The same goes for what it reported
  while a command or an agent of its own still ran. The board and `--json` hold both reports.

### 10. A spec that was not built as written

- **Given**: a session that could not show one acceptance test to hold, and changed another in the spec.
- **When**: its work lands.
- **Then**: both stand among the first things that the session says, each with its reason, for the developer and for an
  agent.

### 11. Work that waits, and a job with nothing to land

- **Given**: a job that waits for the developer's accept, and one that ended with nothing to land.
- **When**: someone sees either.
- **Then**: both come in the same parts. The first says why it waits before all else, and the second why there was
  nothing to do.

## Constraints

- **Decision**: the layout is for a terminal in which no agent runs, so where stdout is a terminal and `AI_AGENT` is not
  set. All else gets the brief form. It does not go by `CLAUDECODE`, which extensions of an IDE set too.
- **Decision**: the form of a report keeps no work from landing, and sends no session back.
- **Decision**: kiln's part holds only what kiln or git knows by itself. What the session told kiln stands in the
  session's part, also where it came in a form that a program can read.
- **Decision**: fixes that a session makes of what a review found need no other review, as now. That is why kiln says
  how many commits came after.
- **Decision**: a review saw what was committed as it started. What the session commits while the review runs came after
  it.
- **Decision**: no key of the board changes for this.
- **Fact**: kiln keeps only the last message of a session today. As it sends work back, it drops the report that came
  with it, from the log as well.
- **Decision**: the cost and the time stand there as the job `job-cost` brings them. Where kiln knows no cost, none
  stands there.
- **Decision**: a session is asked for these parts in as few words as will do, since each job reads them. What ships
  names no review of this project's own, such as `legible`.
- **Fact**: Claude Code passes on 500 characters of a line that a monitor of a plugin prints, and 3000 of what comes at
  once. The coordinator hears of a landing that way.
- **Limit**: the build may try things with at most three real sessions, small ones where a small one shows it.
