# What a job built is not in its report once its landing was refused

Where main moved and the work conflicts, the session ends its turn a second time, and only that second report reaches
the board, the log and the coordinator. It tells of the rebase alone. Whoever has to accept the work never sees what it
built, what it left open and how it was tried, unless they dig in the session's transcript.

## How it was seen

In the log of the project odh, on 2026-12-30:

- `context-per-area` was refused at 04:49 with "its work conflicts with main". Its only `ready` line, at 04:56, has 682
  characters, all on a conflict in one file.
- `journeys` was refused at 07:21 for the same reason. Its `ready` line at 09:22 says "This adds to my earlier report.
  Its two lists, of the lost journeys and of the removed tests, still stand." No line of the log holds that report. The
  coordinator needed the list of removed tests to judge the work.

The `refused` line holds kiln's own words alone, and not what the session said. And `askReport` in
`internal/kiln/words.go` tells each session: "Once work came back to you, report only what is new."

## What should happen

Whoever decides on work, or hears that it landed, can read all that the session reported of it, also where a landing was
refused in between. What they have read already does not come to them as new again.
