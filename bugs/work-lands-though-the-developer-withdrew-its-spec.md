# Work lands though the developer deleted its spec from main

A developer who no longer wants a spec deletes it from main, or renames it, while its session is at work. The work lands
all the same, and the session never hears that the spec is gone. After a rename, the spec also stays under its new name,
as if nobody had built it.

## How it was seen

Throwaway tests at 4f5cbfd: a job builds `.kiln/specs/checkout.md`. A commit on main deletes that file, or moves it to
another name in `.kiln/specs/`. The session ends its turn, and the work lands. Its answer to the session holds no word
of the spec.

`unread` in `internal/kiln/land.go` has a session read a spec again that changed on main. It looks only at files that
main still holds. `kiln drop` is the usual way to call work off, but nothing tells a developer that deleting the spec is
not one.

## What should happen

Work whose spec is gone from main does not land by itself. It waits for the developer, with a note that says so. They
can then drop the job, or have the work land as it is. The same goes for a renamed spec, where the note names the job's
spec as it was. A spec that kiln itself deletes as the work lands is no such case.
