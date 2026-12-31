# A long conversation reaches the coordinator cut, and it may never read the rest

As a coordinator starts, and after each compaction, kiln hands it what it and the developer said to each other since the
notes last changed (`askForNotes` in `internal/kiln/coordinate.go`). That is the output of a hook, and Claude Code cuts
such an output above 10,000 characters: the session then sees the first 2,000 of them, and the path of a file with the
rest.

## How it shows

- In the transcripts of the coordinators of kiln, jig and odh from 27 to 31 December, 7 of 36 hand-overs were cut, all
  in odh. One more came since, of 55 KB. The longer a conversation is, or the longer the notes wait, the likelier it is.
- The text asks the coordinator to read the file to its end. Six times it did. On 31 December at 16:55 UTC it did not,
  and brought no notes up to date. Nobody noticed for an hour: neither kiln nor the board said anything.
- What gets lost is what the developer decided, since the first 2,000 characters hold mostly the oldest words.

To see it, let the developer and a coordinator say more than 10,000 characters to each other with no change of
`.kiln/coordinating.md`, and have the session compact.

## What should happen instead

A coordinator has all that was said since the last change of the notes in its context before it edits them, however long
that is, and does not depend on opening a file by itself for it. Where Claude Code can not take it all, what is missing
must not go by unnoticed.
