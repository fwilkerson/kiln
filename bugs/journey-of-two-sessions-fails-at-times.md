# The journey of two jobs in two Rex sessions fails at times, for whoever runs the journeys

`mise run journeys` failed in 2 of 5 runs on 2026-12-30, on a busy Mac, each time in the same journey:

```text
failed: two jobs in two Rex sessions both show on the board with their specs, and one is answered there: rex block: exit status 3
Error: block target "cart" not found
```

One of the two was with the kiln of 2baa9262. The command that fails is `rex block inspect -s shell cart`, by which
`internal/journeys/journeys.go` checks that the tab of the first job opened in the Rex session `shell`, where a shell is
open in the repository. So the tab was not there, though the board showed the job at work. Where it opened instead was
not looked at.

A failure stops a release, since the hook `pre-push` runs the journeys, and the monitor `journeys` starts a session on
it.

The tab of the first job should open beside the shell each time, and the journey should pass each time.
