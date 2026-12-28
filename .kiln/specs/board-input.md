# One rule decides whether the developer has seen what their input acts on

## Goals

- Everything on the board that reaches a session or ends a job acts on what was on the screen as the developer chose it.
  One place decides whether that still holds, so a new key or a new kind of input cannot leave it out by oversight.
- Words follow that rule too. Today a message can answer a question that the developer never read.
- The developer wants this since each kind of input decides it for itself now. That took five fixes for one idea:
  2e105d6, 89f1594, 33c8539, e358aee and 579f0f7.

## Acceptance tests

### 1. A question comes up while the developer writes

- **Given**: a session at work, and a message to it that the developer has begun on the board with `m`.
- **When**: the session asks a question, and they press return before they could see it.
- **Then**: nothing goes to the session. The board keeps the words, and says that the session asks something now. That
  holds too where the question came up since the board last looked. Once it was on the screen for half a second, return
  answers it. A long message leaves two thirds of the
  room to the list and the question.

### 2. Words that are meant for a question still arrive

- **Given**: a session whose question is on the screen.
- **When**: the developer answers it in words, or presses a key on it and writes words for its next part right away.
- **Then**: the words arrive, as today. `TestWordsFollowTheKeyBeforeThem` holds the second case, and
  `TestWordsGoByWhatTheirWriterSaw` holds that they go at once.

### 3. Someone reads the rule, or breaks it

- **Given**: the finished code.
- **When**: someone asks when a click, a key that answers, accepts or drops, or a message may act, or changes that rule.
- **Then**: one place answers for all of them, and a test fails once the rule is broken for any of them.

### 4. Nothing else changed

- **Given**: the tests of `internal/board`, `internal/claude` and `internal/kiln` as they are before this work.
- **When**: they run on the finished code, and `mise run journeys` does.
- **Then**: all pass. The report names each test that had to change, and why.

## Constraints

- **Fact**: the rule now stands in `board.go` as `shows`, `stands` and `unnoticed`. `keys.go` picks among them for a
  click, `a` and `x`, answers and words. `find.go` decides which row stays selected. Behind the board, `claude.Press`
  and `unchanged` in `internal/kiln/book.go` check again, and `claude.Say` has no check of what the developer saw.
- **Fact**: the bug of test 1 was seen at 4d52066 with the test below in `internal/board`, and not yet in the real
  Claude Code. `*d.calls` then holds `say alpha also rename the flag`. Before return, `d.refuses()` is `""`, and the
  foot names only who gets the words. `claude.Say` takes words for the answer wherever a session asks. This page stands
  in for a report in `bugs/`, so there is none to delete.

  ```go
  d := newDesk(t, atWork("alpha"))
  d.read()
  d.press("m")
  d.press("also rename the flag")
  d.look(kiln.TabNow{Block: "alpha", Name: "alpha", Live: rex.Status{State: rex.Blocked, Kind: rex.Question,
  	Says: "answer: Delete the old orders?"}})
  d.press("enter")
  ```

- **Limit**: `kiln say` goes on answering a question, since agents answer with it.
- **Limit**: what the board refuses today, and the half second after a row or its text comes up, stay as they are. So do
  the checks behind the board, since a session may move on after the board looked.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
