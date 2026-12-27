# A job shows as waiting for the developer for a moment while its session is between two turns

The board puts a job under WAITS ON YOU though nothing waits for the developer, and takes it back a moment later. It
tells Rex of it too, so the developer can be called for nothing. Whoever presses a key for that row then finds that it
no longer applies, as with `a` below.

The journey "work on a file that `"ask"` names waits, and one accept on the board lands it" fails of this now and then,
on 2026-12-27 in 1 of 11 runs at a4fcd3e and in 1 of 9 at c1ba834, on a busy machine. It waits until the board has `tax`
under WAITS ON YOU, and presses `a`. In a run that was traced, the job became ready only after that:

```text
17:57:30.19  the board after the key: AT WORK, "its work is landing", and Claude Code runs its Stop hook
17:57:30.55  the log: passed
17:57:30.73  the log: ready
17:57:30.99  the board: WAITS ON YOU, "a accept"
```

So the board had it there once before, while its work was not judged yet. The likely moment is between the turn that
started the review and the one that hears of its end: the session is idle then, and its review has ended. `JobNow.Waits`
in `internal/kiln/look.go` takes an idle session for one that waits. `kiln events` holds such a state back for 5
seconds, so it and the board disagree here, though they are to share one way to tell.

A job should show as waiting only where the developer has something to do, on the board, in Rex, in `kiln status` and in
`kiln events` alike. The journey should then pass each time, with no fixed wait added to it.
