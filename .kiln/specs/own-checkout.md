# Land a session's work without touching its worktree

## Overview

To land work, kiln rebases it, deletes its spec, runs the gate and moves main. It does the first three in the session's
own worktree, and undoes them where the gate fails. The session may go on there meanwhile, and a kiln that is stopped
halfway undoes nothing. A hunt found 35 bugs that still happen on main, and twelve of them come from this. Two need no
rare moment: whoever accepts work and closes the board before it landed loses the accept without a word, and may leave
the session without its spec.

Afterward, kiln takes the commit that a session finished, and does all of that in a checkout of its own. The session's
worktree and branch hold what the session did, and nothing else.

## Goals

- Nothing that a session wrote or committed is lost or changed by kiln, whether its work lands, fails or is cut off.
- What passes the gate is what lands, whatever the session does meanwhile.
- An accept is final: the work lands, unless the developer tells its session more before that. Otherwise the board says
  why it did not.
- A gate does again only what changed since the last one, as far as the project's tools can tell.

## Non-goals

- Gates side by side. One runs at a time, as today.
- What counts as sensitive, and when an accept ends since the developer said more. Both stay as they are.
- Work that the developer merges by hand, beyond that kiln resets no worktree for it.

## Acceptance tests

### 1. The session goes on during the gate

- **Given**: work that the developer accepted, whose gate runs since main moved.
- **When**: they tell its session more, and it edits a file, commits another and amends its last commit before the gate
  ends.
- **Then**: the accept ends, as today, and the board says so. The worktree and the branch hold all that the session did,
  and that is judged once its turn ends. Where a session goes on without a word from the developer, what they accepted
  lands, and nothing that came after it. Their words also end the landing of work that needed no accept, since they
  may have stopped its session to say that it is wrong.

### 2. The gate fails

- **Given**: work on a spec whose gate fails once it stands on main.
- **When**: the session is told.
- **Then**: it hears what failed, and that the gate ran in a clean checkout, without the files that git ignores in its
  own. Its worktree holds its spec and its work as it left them.

### 3. The board is closed after an accept

- **Given**: an accept whose gate runs.
- **When**: the developer quits the board, or closes the terminal.
- **Then**: the work lands all the same within a few minutes. Until then the board, opened again, shows that it is
  landing.

### 4. kiln is killed at any moment

- **Given**: a landing under way, before, during or after main moves.
- **When**: kiln is killed.
- **Then**: the next look goes on from there. The work lands once and is listed once, or its session hears what is
  missing. The session's worktree is as it left it. What the killed gate had started is over before another gate runs in
  that checkout.

### 5. More to do after a landing

- **Given**: a session whose work landed and whose tab is still open.
- **When**: the developer gives it more to do, and it finishes that.
- **Then**: what it changed since its landing lands, also where it amended a commit that had landed, or took something
  out of it. Nothing lands twice, and what the developer reverted on main stays reverted. A session that only goes back
  to where its work began takes nothing out of main, since it may just start anew.

### 6. Two landings in a row

- **Given**: this repository, and a gate that just passed.
- **When**: work that changes one bug report comes to its gate, from another session.
- **Then**: the gate reuses the test results that still hold, and takes under 3 seconds.

## Constraints

- **Decision**: kiln's checkout stays from one gate to the next, with the files that git ignores, so that installed
  packages and the caches of tools go on counting. A gate sees none of the ignored files in a session's worktree, so its
  commands install what they need, as the README asks today.
- **Decision**: what passed in a session's worktree need not count in the gate. The tests of what changed run again
  there, and `CLAUDE.md` no longer promises otherwise.
- **Decision**: where work conflicts with main, or fails only on top of it, its session rebases and repairs it in its
  own worktree. No one else resolves a conflict.
- **Limit**: it adds no setting.
- **Limit**: it needs git 2.45 or newer, which merges two commits without a checkout.
