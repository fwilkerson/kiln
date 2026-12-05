# The verify agent that kiln init writes holds a sentence that GoLand reports as a double negative

Found 2026-12-05, when `kiln init` merged kiln's new defaults into odh.

## What happened

The comment that opens `internal/kiln/defaults/agents/verify.md` says: "The tests must fail on main's code, on tests
alone: a test that does not compile names no failed test." `kiln init` offered that sentence to odh's
`.kiln/agents/verify.md`. With the sentence in the file, odh's `go tool inspect` printed:

```text
.kiln/agents/verify.md:11: This phrase contains a double negative. (GrazieInspection)
```

odh commits only while `go tool inspect` prints nothing. So odh keeps its own wording of the sentence: "The tests
must fail on main's code, on tests alone, so a test must compile there to prove anything." The default's wording
before this one, "a test that does not compile proves nothing", drew the same finding in odh. Since odh's sentence
differs from the default's, each `kiln init` that changes the default's sentence leaves a conflict in odh's file,
as this one did.

In kiln's own checkout, `go tool inspect` printed no finding for the same sentence in `.kiln/agents/verify.md` on
2026-12-05. So kiln's inspect monitor never sees it.

## What should happen

The default's sentence says the same with at most one negation, such as "a test must compile on main to name a
failed test". GoLand's grammar inspection, as odh runs it, then reports nothing in a `verify.md` that `kiln init`
wrote.

## How to see it

In odh, put the default's sentence into `.kiln/agents/verify.md` and run `go tool inspect`. It prints the finding
above.

The fix changes a file under `internal/kiln/defaults/`. `TestOwnInitRecord` then fails until `kiln init` runs in
kiln's own checkout, which no session may do. `.kiln/specs/app-server.md` tells of a build that stopped at its gate
for that reason. So once only that test fails, the fix's session asks for the developer.
