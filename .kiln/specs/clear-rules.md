# The rules for accepts and landings read well the first time

## Goals

- Someone who has not seen kiln's code for half a year can read `rules.go` and `guard.go` once and understand them.
- Names are short again. The work before this one gave functions names that say what they do, and some became whole
  sentences, such as `trackMonitorAndReturnIfNewlyBroken`. That was the fault of its spec, which said that a longer
  name is fine and had each name judged without a comment.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. Names that became too long

- **Given**: `kilnFilesChangedButNotOnMain`, `computeKilnFilesChangedButNotOnMain`,
  `trackMonitorAndReturnIfNewlyBroken`, `carryDeveloperAcceptToRebasedChange` and `recordSessionCouldNotBeTold`.
- **When**: someone reads a call of each.
- **Then**: the name has about two to four words, and with the receiver, the arguments and what takes the result, it
  tells roughly what the function does or gives back. The comment says the rest, in no more sentences than that takes.

### 2. Names that do not tell

- **Given**: these, and what a reader stumbles on:
  - `behind` in `guard.go`: behind what? It returns the paths that names lead to through symlinks.
  - `frees`: it decides whether work may land.
  - `covers`, `covered` and what a review "covers": three things with one word.
  - `meets` and `meet`: one letter apart. `lands`, `covers` and `frees` ask something, and these two change the job.
  - `catchUp` in `land.go`: it sounds like a branch that catches up with main, and records a landing that a killed kiln
    could not.
  - `adds` in `land.go`: what adds what to what? It says whether a session changed anything between two commits.
  - `lacksReview`: it reads as a yes or no, and returns words for a message.
  - `vetted`: `Unheard` holds reviews that still run, so nothing there is vetted yet.
- **When**: someone reads a call of each, or a use of the type.
- **Then**: the same holds as in test 1.

### 3. What is not said

- **Given**: the code as it is.
- **When**: someone reads it.
- **Then**: they learn from it, without a search:
  - in `behind`: why the list grows while the loop goes through it. The check of whether a path is in the repository
    stands there once.
  - at `same`: that it leaves out `Withdrawn`, and why that is right. `frees` looks at that before.
  - in `why`: why it passes false for `accepted` where the spec is gone. That is on purpose, and a test holds it.
  - on `frees`: its last sentence, "No accept from before main lost the job's spec or report counts", in a form that
    one need not read twice.
  - at `onTurn`: that `begins` in the place for the review begins none. It opens again one that closed.
  - at `Held` and `Accepted` in `book.go`: how nil differs from the zero value, and why that matters. Work once landed
    without the developer's word because the two were one.

### 4. Nothing else changed

- **Given**: the tests as they are before this work.
- **When**: they run on the finished code.
- **Then**: all pass, with no change but the names.

## Constraints

- **Decision**: the methods of `rules.go` stay there, also those with one caller, since that file holds each rule for an
  accept, a landing and a review.
- **Decision**: code that reads well stays as it is. In `behind`, the part that reads the symlinks out of git stays in
  the function.
- **Limit**: the keys and values that kiln writes to its book and its log stay as they are.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
