# An accept still counts after its job got stuck, so the work lands later without a new one

The developer accepts sensitive work, and it conflicts with main. kiln tells the session to repair it, and the accept
lasts for that repair. Where the job then becomes `stuck`, the accept should end, and does not. The comment on `Accept`
in `internal/kiln/job.go` says so: "It ends once kiln stops for any other reason".

## How I saw it

At c083cdd, in a throwaway test on the shop of `internal/board/land_test.go`. The work changes a file named in `"ask"`
and one that conflicts with main. After `accept`, one of these happens:

| What happens                                                              | The job then              | After the session's next turn |
|---------------------------------------------------------------------------|---------------------------|-------------------------------|
| The developer closes the session while it repairs the work (`SessionEnd`) | `stuck`, accept still set | landed on main                |
| The session cannot be told of the conflict (`rex send` fails)             | `stuck`, accept still set | landed on main                |
| The developer types words to the session                                  | `working`, accept gone    | `ready`, not on main          |

In the next turn, the session had rebased and committed the same change to the sensitive file. Another change to that
file does wait for the developer, since the accept holds only for that very change. What else the work changes by then
lands with it.

From reading alone: `revive` in `job.go` may leave the accept in the same way.

## What should happen

A job that is `stuck` has no accept that still counts. Once its session goes on, sensitive work becomes `ready` and
waits for the developer, as in the third row. An accept still lasts while the session repairs the work, and where kiln
itself is cut off.
