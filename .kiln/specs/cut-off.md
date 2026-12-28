# What kiln was killed at goes on

## Goals

- No job is left behind where kiln is killed between two steps. Today two are, and only a lock or an open tab shows it:
  - kiln refused the work, and was killed before it told the session why. The book says that the job is at work, and its
    session never hears. If it ends its next turn on the same commit, the job is stuck.
  - The developer dropped a job, and kiln was killed after it closed the tab. The next look opens the tab again, and the
    session goes on with work that they dropped.
- The book says what has to happen next, and a lock only that a kiln which is alive is at it, as with a landing now.
- `landing`, which moves to a package of its own next, can return what a session has to do, and need not hold its lock
  until the session heard it.

## Acceptance tests

### 1. kiln is killed before the session hears why its work was refused

- **Given**: a job whose gate fails, and a `kiln land` that is killed with `kill -9` as it is about to tell the session.
  Once the session's tab is open, and once it is closed.
- **When**: another kiln looks.
- **Then**: the session hears once why the gate failed, and not that it was cut off. The job does not wait for the
  developer meanwhile. If the session then ends its turn on the same commit without a fix, the job waits for them, as
  today.

### 2. A session was only reminded

- **Given**: a job whose session has yet to hear why its work was refused, and which left a command running.
- **When**: its turn ends, and kiln reminds it of the command.
- **Then**: it still hears why its work was refused.

### 3. kiln is killed in the middle of a drop

- **Given**: a job at work, and a `kiln drop` that is killed at any step after the developer dropped the job.
- **When**: another kiln looks.
- **Then**: it finishes the drop: the tab, the worktree, the branch and the job are gone, and the log tells of one drop.
  No tab opens for that job, and its monitor leaves alone what it was for.

### 4. The developer accepts a job twice

- **Given**: a job that waits for the developer, and a `kiln accept` that waits for its work to land.
- **When**: they accept it again, on the board or with `kiln accept`.
- **Then**: the second one says at once that the job was accepted already and that its work is landing. The first goes
  on.

## Constraints

- **Decision**: for the first, a job in the book holds what its session has yet to hear: the words, the versions of
  specs and reports to read with them, and the commit they are about. The versions count as read once the session heard.
  What becomes of this part, as something happens to the job, stands in the table of `internal/job/fate.go` with the
  other parts, and is not spread over the methods.
- **Decision**: another kiln takes over after a minute, as it does for a session whose tab closed. The first one may
  still be at it before then. So a session may hear the same twice where kiln was killed just after it spoke. That does
  no harm.
- **Decision**: the lock of an accept goes, since the book already says that the job was accepted. The page of
  `internal/book` on the locks is brought up to date.
- **Material**: a trial of the first, the second and the fourth is in the clone
  `/private/tmp/claude-501/s/770079500511/scratchpad/landing-design/clone`, on the
  branch `fix-heard` and in the commit `97c0fdd` of `no-accept-lock`. Nobody reviewed it. Take from it what is good, and
  leave the package `landing` there alone.
- **Rule that is costly to break**: no work is lost, and nothing lands without what `Facts.MayLand` asks for.
- **Limit**: see each test of a kill fail on today's code before you fix it.
- **Limit**: the three are a commit each: what a session has yet to hear, the drop, and the lock of an accept.
- **Limit**: leave alone a hook that is killed while it judges a turn. The board says that the session stopped, so the
  developer sees it.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
