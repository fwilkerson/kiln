# Return on the board says "went to" a session, and the Rex app stays where it is

The developer selected the job `mise` on the board and pressed return, to get to its session. The foot said "went to
mise" in green, and Rex went on showing the board. Without this key they cannot get from the board to a session at all.

This was reported once before and closed as fixed, without anybody pressing return in Rex. That fix covered return on a
monitor and on a past event, and a tab in another Rex session. What is known of the case that is left:

- `Focus` in `internal/rex/rex.go` runs `rex focus`. Where the board and the tab are in one Rex session, it returns
  there and reports success. Only for a tab in another session does it go on to `rex do session.select`, which tells the
  app itself what to show.
- Jobs open in the board's own Rex session first (`place` in `internal/kiln/job.go`), so the first case is the usual
  one. No test covers it.
- It looks as if `rex focus` changes which tab the server calls active, while the app does not follow. Nobody has tried
  this, and Rex's help does not say. It was not recorded in which Rex session the tab of `mise` was.

Return should bring the session's tab to the front in the Rex app, wherever that tab is. Where it cannot, the board
should say so and not claim that it went there.

Tests with a stand-in for `rex` passed the last time while this was broken. So it counts as fixed once the app was seen
to switch, in one Rex session and between two. What `rex window ls` calls active is no proof of that. Trying it moves
the developer's screen, so ask them for a moment first. If it was not tried, the report has to say so in its first
sentence.
