# A release tag goes out without the journeys where its commit was pushed before

Whoever releases kiln relies on the hook before a push, which runs the journeys and stops a release tag while one fails.
Where the commit of the tag is on GitHub already, the hook skips them and the tag goes out. That is the usual order,
since one waits for CI on main before the tag. Nothing else runs the journeys before a release.

## How it was seen

v0.8.0 went out like this on 2026-12-28. main was pushed, and CI passed. Then `git push origin v0.8.0` said:

```text
○ 1 skipped
  ○ journeys  · no matching push files
```

The journeys were then run by hand, and passed. The test of this hook in `internal/checks/checks_test.go` pushes main
before the tag too, and does see the journeys run. Its clone differs from a real one in that main tracks no branch
there. That is a guess at the reason, and nobody has proved it.

## What should happen

A push of a release tag runs the journeys with the kiln of that tag, whatever else the push brings and whatever the
remote holds already. A push without such a tag goes on as today, and costs no journeys.
