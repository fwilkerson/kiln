# A monitor for Go packages whose tests run again in each checkout

## Goals

- kiln ships a sixth monitor, `uncached-go`. Each night it finds the Go packages whose test results Go cannot take over
  from one checkout to the next, and has one session fix them.
- The developer wants this because each session works in a worktree of its own, and the gate in one more. A package that
  Go cannot answer for from its cache runs again in all of them. In one of their projects, 14 packages did so, and the
  tests took 38 seconds at each turn in place of one. Nobody saw it, since the tests passed.
- It costs no tokens on a night when it finds nothing.

## Acceptance tests

- `kiln add` lists `uncached-go`, and `kiln add uncached-go` copies it into a project. The README describes it in its
  table of monitors, and says for which projects it is worth adding.
- In a scratch project with a test that opens a file of the module by its path, one that calls `t.Chdir`, and healthy
  packages, the check names the first two packages and none of the others. Once both are fixed, it prints nothing.
- It prints the same text on two nights where nothing changed.
- If a test fails, or the project does not build, the check fails and shows what `go` said. It does not name the package
  as one to fix, and it does not say that all is well.
- It leaves nothing behind in the project or in the folder for temporary files, also where it fails.
- The prompt has a session find why each package runs again and fix that in the test, with nothing less proved than
  before.
- All else that kiln does works as before.

## Constraints

Decided:

- It is like `flaky-go`: `every: 20h`, `between: 1-6`, `agent: kiln:fixer`, and one session for all that a night finds.
- Any Go project can use it, also one without `jig`, and no text that ships names a project of the developer's. A
  project whose tests run through another command, such as `go tool jig test`, can say so in its copy, as a project
  names its own command for `kiln deps`.
- It leaves out a package whose tests take under a second, since a session would cost more than that saves.
- kiln's own commit check in `internal/githooks/elsewhere` stays, and kiln does not add this monitor to itself. That
  check does nearly the same for one commit. Whether the two share code is yours to judge.
- The developer has shell only for a command or a few in a row. What loops, keeps state or decides is Go with tests.

Facts, each found by trying it:

- Go takes a result over to another checkout only if the tests ran with `-trimpath`. `go tool jig test` sets that, and
  `go test` does not.
- A result counts in one checkout alone where a test opens a file of the module by its path, or changes its folder. A
  relative path does not help. What does: embed a file that the test only reads, pass a folder along in place of
  `t.Chdir`, or move a test that needs the whole checkout to a small package of its own.
- Go keeps no result where a file that the test opened is under 2 seconds old, as each is in a new clone. So the first
  clone has to be tested twice before Go keeps a result for that clone. One run is enough here: Go keeps the result of a
  test that opened no file of the module at once, and never takes any other over to the second clone.
- The order in which a test opens files counts too. So where tests run side by side, a package can be cached one time
  and not the next. One night may miss it and another finds it, and that is good enough: build nothing for it.
- `go test` marks what came from the cache with `(cached)`.
- mise refuses the config of a new clone until it is trusted. `MISE_TRUSTED_CONFIG_PATHS` with the folder of the clones
  trusts it for one command. A project need not have mise.

Limits:

- Try it in scratch repositories. Start at most two paid sessions there, to see one fix what the check found.
- Leave the developer's other projects alone, and their monitors.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
