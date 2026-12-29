# Raise jig to v0.8.0

## Goals

- kiln uses jig v0.8.0 in place of v0.7.0. A commit then no longer stops at a Go comment that is a few columns too long,
  since jig wraps it, and `git commit` with the names of files passes the first time with jig's fixes in it. Both cost
  sessions a turn again and again.
- Whatever this repository says or does only because jig v0.7.0 lacked these two is gone, if there is anything.

## Acceptance tests

1. `go tool jig version`, or `go.mod` where jig has no such command, says v0.8.0, and `go tool jig check` passes.
2. In a scratch clone, a commit of a `.go` file with a paragraph of a `//` comment that is 125 columns wide passes the
   first time, and the committed comment is wrapped at 120.
3. In a scratch clone, `git commit -- <file>` with a Go file that needs formatting passes the first time, and the commit
   holds the formatted file.
4. `mise run check` passes, and a second run of `go tool jig test` in a new clone takes all results from the cache, as
   before.

## Constraints

- `GOTOOLCHAIN` is `local` on this laptop, so the upgrade is
  `GOTOOLCHAIN=auto go run github.com/fwilkerson/jig@v0.8.0 init`. It writes over its own files, and changes no config
  that is kiln's. The message of jig's tag v0.8.0 tells what changed.
- Raise no other tool or dependency beyond what `jig init` brings. The monitor `deps` raises the rest.
- kiln's own check `internal/githooks/elsewhere` stays. It may move to jig later.
- Something in jig itself that is wrong goes into your report, and not into this repository's `bugs/`.
- Ask before you change anything else, and file what else you find wrong here with `/kiln:bug`.
