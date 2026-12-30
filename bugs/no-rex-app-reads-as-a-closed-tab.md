# The board says that a job's tab is closed, though only the Rex app is missing

Where no Rex app is connected to Rex's server, such as after the developer quit it and reached the board another way,
`⏎` on a job tells them that its tab is closed. The tab is open, and its session goes on or waits in it. They may take
the session for lost, and drop the job.

## How it was seen

In a trial with kiln built from 7194ddf, on two Rex servers without an app. A job's session waited with a question, and
its tab was open in `rex block ls --all`. `⏎` on that job answered:

```text
the tab is in the Rex session ask-trial: its tab is closed
```

- `Server.Focus` in `internal/rex/rex.go` runs `rex focus`, which succeeds, and then `rex do session.select`.
- Without an app, that second command prints `client target default not found: no app client is connected` and exits
  with 3. Tried by hand in Rex as installed on 2026-12-30.
- `Server.run` turns each exit code 3 into `ErrGone`, which says that the tab is closed.

## What should happen

- The board says that no Rex app is connected, and in which Rex session the tab is.
- It still says that a tab is closed where it is.
