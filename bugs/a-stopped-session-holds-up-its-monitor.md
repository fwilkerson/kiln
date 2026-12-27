# A session that stopped holds up its monitor, though it waits for the developer

A monitor starts only as many sessions at a time as its `sessions` says. A job that waits for the developer is not to
count there, as the comment in `Monitor.free` says: "A job that waits for the developer keeps its item, and holds up no
other". That is so for a session that asks something. One that stopped still counts, so the monitor starts nothing else
until the developer comes back. At night, one session that broke off can hold up all other bugs.

## How I saw it

At 7a9d61b, in a throwaway test. A monitor with `sessions: 1` found two items, and the job of the first has been like
this for an hour:

| Rex says of the session   | `JobNow.Needs` says | The monitor starts the second item |
|---------------------------|---------------------|------------------------------------|
| `blocked`                 | `permission`        | yes                                |
| `idle`, `done` or `error` | `stopped`           | no                                 |

`Repo.asking` in `internal/kiln/tick.go` decides by itself whether a job waits, and looks only for `blocked`. The board,
Rex, `kiln status`, `kiln events` and `kiln wait` go by `Needs`.

## What should happen

A job that the board lists under WAITS ON YOU takes none of its monitor's sessions. As today, a monitor still looks
where Rex does not answer, and one without `each: line` has one job at a time.
