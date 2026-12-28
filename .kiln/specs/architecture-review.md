# Someone new finds their way in the whole of kiln's code

## Goals

- The developer wrote none of the code. They look at the folders, the names of packages and what `go doc` prints, and
  know where a thing is, what is a rule and what has an effect.
- The packages were moved out of `internal/kiln` one at a time, and each saw only what stood then. This looks at all of
  them at once, and mends what only shows now.
- Nothing changes for a user.

## How to go about it

An earlier design was better for a fresh look at it, and this is what made it work:

1. Begin with `ARCHITECTURE.md` and the code. Write down how you would divide it, what each package exports and what
   each hides, before you read any note of ours.
2. Then read `/private/tmp/claude-501/s/770079500511/scratchpad/landing-design/review-notes.md`, which holds what
   we noted on the way.
3. Try what you want to change on the real code before you settle on it. Keep what makes the code plainly easier to find
   or to change, and leave the rest.

Ask of each exported name who calls it, whether it is in the right package, and whether it could be private. Ask of each
package whether it has one subject, and a small interface over much that it hides.

## Acceptance tests

### 1. kiln does what it did

- **Given**: main before this work and after it.
- **When**: the tests and `mise run journeys` run.
- **Then**: all pass. The report names each test that changed in more than names and places, and why.

### 2. Someone new looks for something

- **Given**: an agent that has not seen this code, and gets only `ls internal` and what `go doc` prints of each package.
- **When**: it is asked where each of ten things belongs, such as a new key in `kiln.json`, a new reason to send a
  session back, or a new state of a tab. You choose them before you change anything.
- **Then**: it names the right package at least as often as it did before the work. The report has both results, and
  what it guessed wrong.

## Constraints

- **Decision**: you may refactor as needed. Each change is a commit of its own that passes the checks and says why.
- **Decision**: ask the developer before you undo what `ARCHITECTURE.md` says they decided, before you add a package to
  its table or drop one, and before anything changes for a user.
- **Limit**: no rule of `job` or `landing` gets weaker. No caller may set what they protect.
- **Limit**: the gate stays at about 5 seconds.
- **Limit**: the report says what you looked at and left as it is, and why, in a few lines.
- **Not part of this**: how the code reads line by line. A job of its own does that next.
- File each bug that you find with `/kiln:bug`.
