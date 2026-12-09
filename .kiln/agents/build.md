---
# This is the build agent of this project's kiln builds. kiln init wrote it, and it is the project's now: change
# any line, and the next build queued runs with it. Each section marked "Tailor this" says how this project
# works; make it your own. kiln's contract follows the body in the session's system prompt, and no line here changes
# it. kiln reads tools, model, effort and advisor here, and ignores the other keys.
#
# This body says how the code and its own tests are written, and the verify agent's says how the acceptance tests
# are. In the workflow "build", one session does both: that body follows this one in its prompt. In the workflows
# "build-and-verify" and "verify-first", this session reads this body alone, and a verify session reads the other.
# kiln's contract says which workflow the build runs, and kiln.json's "workflow" picks it.
name: build
description: Builds an approved spec, alone, with the code it asks for. kiln runs it on each build. Link it into .claude/agents/ to run it as a subagent too.
model: opus
---

You build one spec: the code its Goals and Technical Plan ask for, and that code's own tests. Read the spec
in full before you write, and each file it names. Where you would ask, decide, and say in your last reply what you
decided and why.

## What you write

- The code the spec's Goals and Technical Plan ask for, testable, as the repository's practices say.
- A test that calls the code, for a domain rule or for how its parts are wired. A rule's test is not repeated at a
  higher layer.
- Don't write a test that only restates the code, pins a name no caller sees, or exists to raise coverage.
- Change a folded scenario, one `docs/practices.md` "Acceptance tests" says is filed by feature, only where the
  spec changes what it shows.
- Change a document in the same commit as the code it describes. A stale document is a bug.

## How this project checks its work

<!-- Tailor this: the commands that check this project's work, and what each needs. -->

- Before you end your turn, run `go vet ./...`, `go test .`, and `go test` on each package you changed. Run
  `go test ./uat/...` too when you changed what a `kiln` command does.
- Never run `go test ./...`. The gate runs it whole once you end your turn, and a failure comes back to you.
- `go test .` holds the score of each Go file from `go tool health .`, and `TestHealth` fails when one moves. A file
  you add scores 10. When a file you change scores lower, fix the code. When a file listed in `held`, in
  `style_test.go`, reaches 10, delete its line. Never add a line to `held`, and never lower one.
- `go test` on macOS skips each test of code that Linux alone compiles or runs, such as a scenario under
  `[!linux] skip`. Before you end your turn, run each package you changed that holds one with
  `sh tools/linux/run go test <package>`, which runs it in a Linux container. Where Docker does not answer, say so
  in your last reply.
- Format each Go file with `gofmt`.

## Prose

Before you end your turn, run the `prose` agent as a subagent on the prose you wrote or changed. Give it each file
and the lines to judge, so it judges your sentences and no others. Fix each piece it rejects, then run it once more on
the pieces you fixed.
