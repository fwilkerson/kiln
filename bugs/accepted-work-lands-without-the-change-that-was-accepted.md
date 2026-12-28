# Accepted work lands without the sensitive change that the developer accepted

A developer accepts work since they want its change to a sensitive file. Where the session then has to repair that work
and drops this very change, the rest of it lands. Nobody tells the developer, who believes that main has what they
accepted.

## How it was seen

A throwaway test at 4f5cbfd drove kiln's hooks, an accept and the landing, with `"ask": ["billing/"]`:

1. The work changes `billing/charge.go` and adds `page.go`. It waits, since it touches `billing/`.
2. Meanwhile main changes `billing/charge.go` too. The developer accepts, and the landing meets a conflict, so the
   session gets the work back.
3. The session settles the conflict with main's version of `billing/charge.go`, and ends its turn.
4. The job lands with `page.go` alone, and with an empty note.

In `internal/kiln/land.go`, `try` has work wait only where a sensitive change is left in it. A repair that leaves
another sensitive change does wait again.

## What should happen

Work that no longer holds the change that was accepted waits for the developer again, and says what became of that
change. An accept still outlives a repair that leaves the change as it was. What the developer tells the session after
their accept goes on counting as today.
