---
name: bug
description: Files a bug report in bugs/, for a fix by a session of its own. Use it when the developer describes a bug they do not want fixed right now, such as finished work that does not do what its spec said, or when you find one that is outside your task.
argument-hint: <what went wrong>
---

# File a bug

Write `bugs/<what-goes-wrong>.md`, for someone who never saw this conversation:

- a title that says what goes wrong, for whom
- how you saw it: the command, the input, or the lines of code that show it
- what should happen instead, but not how to fix it

Bugs that likely have one cause go in one report, with each way to get there. A fixer reaches only the source that its
report shows, and two reports of one source get two sessions that build the same fix.

If `bugs/` holds a report of it already, add to that one. Commit the file by itself, as in
`docs(bugs): report the lost last page`. The monitor `bugs` picks it up, or `kiln run bugs` does so now.
`kiln run bugs bugs/<what-goes-wrong>.md` starts the fix of that report alone, and passes on any words after it.
