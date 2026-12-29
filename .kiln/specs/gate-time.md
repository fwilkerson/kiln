# The gate is fast again

## Goals

- **Work that passed in its session does not run its tests again in the gate.** The commit hook has run them on the same
  code by then, so such a gate takes about 3 seconds. Since `job-cost` landed on 28 December, 7 of 8 gates took 32 to 55
  seconds.
- **Tests that do have to run take far less time.** They run again wherever main moved under a job, or a tool got
  another version. All of them take 43 seconds on this laptop, of which two packages take most: `internal/kiln` 33
  seconds by itself, and `internal/board` about 28.
- **The next test that spoils this is noticed**, as this one was not for eight gates.

The developer saw gates take from 3 to 85 seconds, and wants that range small. While one gate runs, all other work waits
for it.

## Acceptance tests

1. Clone the repository twice. Run `go tool jig test ./...` in the first clone, and then in the second. The second takes
   each package from the cache, and about 3 seconds.
2. On a quiet laptop, `go tool jig test -count=1 ./...` takes under 15 seconds. If it cannot get there without a loss,
   the report says how far it got, and what takes the rest.
3. Have a test open a file of the checkout by its path, as `TestTheLogTellsWhatWorkCost` does today. Something that runs
   before the work lands says so, and names the test or its package.
4. Each thing that a test proved before is still proved: break the code in a few of the places whose tests changed, and
   see them fail.
5. `mise run check` passes ten times in a row, and so do the tests with `-race`.

## Constraints

- **The cause of the first is known.** `TestTheLogTellsWhatWorkCost` in `internal/kiln` calls `StatusLine` with the
  input of `claudetest.Status`, which names no project folder. So `claude.OwnStatusLine` opens `.claude/settings.json`
  in the working directory, which is the checkout. Go then counts the result of the whole package for that checkout
  alone. With that one test skipped, a second clone took 2.9 seconds. A binary from `go test -c` writes what it opens to
  the file that `-test.testlogfile` names, and Go goes by the same list.
- **For the second, look first at the tests that run one after another.** In `internal/kiln` they take 27 of the 33
  seconds, and the processor is mostly idle meanwhile. They cannot use `t.Parallel`, since they set PATH and other
  variables for the whole process, as `rextest.Fake` does.
- **No test goes because it is slow.** One goes only where another fails on the same break.
- **No sleeps**, and no longer or shorter timeouts, to win time.
- What kiln does for its users stays as it is. Code may change so that a test can hand it what it now takes from the
  environment, but only where the code reads no worse for it.
- The gate keeps running each check that it runs today. jig is another repository. If the best place for a part of this
  is there, say so in your report, and do not change it.
- `CLAUDE.md` says that the gate takes about 5 seconds. Correct it, in few words, if that is not what you measure.
- This needs no paid session. Start none to try things.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
