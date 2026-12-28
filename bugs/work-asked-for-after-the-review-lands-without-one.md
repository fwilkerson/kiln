# What the developer asks for after the review lands without a review

A job needs one review, and keeps it until it lands. So where the developer has a session build more after its review,
the new code lands with nobody having looked at it. The developer decided on 2026-12-27 that such work needs a review
too.

## How it was seen

Throwaway tests at 4f5cbfd, in a project with `"review"` in `.kiln/kiln.json`. Each landed a new file that no review had
seen:

- The review ran, and the job was ready and waited for the developer. They told the session to build one thing more. It
  committed that and ended its turn.
- The review ran. Then the developer changed the spec on main, and the session built what was new in it.

Some sessions run another review by themselves. Nothing asks them to, and nothing checks it. In
`internal/kiln/rules.go`, the review of a job stays through what the developer says.

## What should happen

- Work that a session commits because of the developer's words, or because its spec changed, lands only once a review
  has seen it. The session is told so at a time when it can still act on it, as it is for the first review.
- What needs no other review today goes on without one: fixes of what the review found, and repairs after the gate or
  main refused the work.
- Words that lead to no new commit, such as a question, cost no review either.
- A review costs minutes and tokens, so one is enough for all that came since the last.
