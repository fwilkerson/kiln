# Work that follows `kiln done` lands without the project's review

A session that reviewed its work, threw it away and ran `kiln done` keeps that review. Where the developer then gives it
more to do, the new work lands and nobody reviewed it. A session that ends its turn with nothing to land, and does not
run `kiln done`, loses the review and owes another.

## How I saw it

At 105faae, in a throwaway test on the `shop` of `internal/kiln/finish_test.go`, with `"review": "/code-review"`. The
session of a bug commits a file, runs the review, and resets its branch to where it began. Then:

| What the session does | The developer says "add pay.go", and it commits that and ends its turn |
|-----------------------|------------------------------------------------------------------------|
| `kiln done "no bug"`  | the work is on main                                                    |
| only ends its turn    | kiln tells it that it owes `/code-review`                              |

In `internal/kiln/rules.go`, `onDone` lets the review stay, and `onVerdict[Asks]` ends it.

## What should happen

What a session does after `kiln done` is new work, and needs a review of its own, as after a landing.
