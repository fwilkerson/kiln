# TestAnAcceptOutlivesTheBoard now and then fails in CI, for whoever pushed

A push that changed only specs got a red CI run:
[52317873726](https://github.com/fwilkerson/kiln/actions/runs/52317873726), on commit `1cb188c`. The runs before it
passed with the same code. The one failure in it:

```text
--- FAIL: TestAnAcceptOutlivesTheBoard (2.40s)
    testing.go:1619: TempDir RemoveAll cleanup: unlinkat /tmp/TestAnAcceptOutlivesTheBoard2576274753/001/shop-TestAnAcceptOutlivesTheBoard2576274753/.git/kiln: directory not empty
```

No check of the test itself failed. Something still wrote into `.git/kiln` while the test's folder was being deleted.

The test, in `internal/board/land_test.go`, accepts two jobs, whose landings go on in processes of their own. It ends
once main holds the files of both. From reading it, and not from a run that shows it: main has the work before such a
process is done, which then still writes the book and the log.

## What should happen

The test passes each time, and nothing that it started still runs or writes once it is over. It still fails where an
accept does not outlive its board.
