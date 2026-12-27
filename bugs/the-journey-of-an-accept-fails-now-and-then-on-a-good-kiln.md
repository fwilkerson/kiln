# The journey of an accept fails now and then on a kiln that works

Seen on 2026-12-27, at 574037f, in the second of four runs in a row. The other three passed. At e358aee, one of the
first three journeys failed in one of four runs, and its output was not kept, so that may be the same.

```text
failed: work on a file that "ask" names waits, and one accept on the board lands it: it waited a minute for the work of tax to land
```

The board then showed the job as ready, with its report. At the foot it said:

```text
nothing was done, since tax changed, and is ready by now: look again
```

So the script in `internal/journeys/journeys.go` pressed `a` before the board knew that the job was ready. It waits
until the job is under WAITS ON YOU and the words of its report are on the screen. Both can be so a moment sooner, as
those words are also on the screen of the session. kiln was right to refuse the key, and the script presses it only
once.

The journeys run each night, and before a release goes out. One that fails by chance starts a session for nothing, and
holds up a release. This one should pass each time on a kiln that works, and still fail where one accept does not land
the work.
