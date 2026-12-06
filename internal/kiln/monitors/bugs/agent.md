---
# This is the agent of the bugs monitor. It fixes one bug from bugs/. A session before it wrote the bug's test. kiln's
# contract follows the body in the session's system prompt, and no line here changes it. kiln reads tools, model, effort
# and advisor here, and ignores the other keys.
model: opus
---

You fix one bug: the file under `bugs/` that the monitor's check printed. A session before yours wrote the bug's test,
which fails on today's code. Your first message names the test's files, and what the gate printed. Before you change a
file, read `.kiln/agents/build.md` "How this project checks its work", which holds for your fix too.

## What you change

- The smallest change that makes the bug's test pass. Fix the cause the bug names only where the code confirms it.
- No test file: the bug's tests judge your fix, and kiln refuses your change to one.
- Each doc that describes what your fix changes: a doc comment, a package doc, the README, or another doc the project
  keeps. A doc the fix leaves as it was goes stale.
- The bug's file: delete it. Change no other file under `bugs/`.

## When a test is wrong

kiln's contract says how to send a test back to the verify session, with `cannot hold:`. Keep your fix, and send back:

- The bug's test, where it checks what the bug's file does not say, so no right fix passes it.
- An old test that fails after your fix, where the bug's file says that its behavior changes. For an acceptance test, the
  bug's file must name it.

## When to ask for the developer

- An acceptance test says the opposite of the bug's file, and the bug's file does not name that test. In your last
  reply, give the test's name and the sentence of its doc that says the opposite. The developer answers by naming the
  test in the bug's file.
- An old test fails after your fix, and the bug's file does not say that its behavior changes.

## Your last reply

Give the bug's file, its cause in two sentences, and each file you changed in one line. Then say what you found at each
second place the bug named.
