# TestReadmeLandsAFix leaves a process and a temporary folder behind, for whoever runs kiln's tests

In some runs, `TestReadmeLandsAFix` in `cmd/kiln/docs_test.go` passes while a `kiln tick bugs` that it caused still
runs. That process lives on for up to 61 seconds, though the test has deleted its program and its repository. In some
runs, a folder `kiln-docs-*` also stays in the temporary directory for good, since a kiln process writes there after the
test deleted it. They pile up: one laptop held 23 of them from two days.

## How it was seen

On commit 7d4ad68, on macOS with 18 cores. It depends on timing, so this runs the test 96 times, 12 at once, with a
temporary directory of its own:

```sh
go test -c -o /tmp/docs.test ./cmd/kiln
mkdir /tmp/docs-left
cd cmd/kiln
seq 96 | TMPDIR=/tmp/docs-left xargs -P 12 -I{} /tmp/docs.test -test.run TestReadmeLandsAFix
ps -axo pid,ppid,etime,command | grep '[k]iln tick bugs'
sleep 65
find /tmp/docs-left -type f
```

In one such series, all 96 runs passed. Right after them, 24 processes like this one still ran, and none did 66 seconds
later:

```text
5112  1  00:28  .../TestReadmeLandsAFix3282398209/001/kiln tick bugs
```

Seven folders stayed. A second series left 2 processes and 4 folders. Each folder held only `shop/.git/kiln/`, with
either `tick.lock`, or `book.json` and `log.jsonl`. Run one at a time, 3 of 23 runs left a process, and none a folder.

The process is the one that `Repo.detachFollow` in `internal/kiln/tick.go` starts as a job ends. `Repo.Follow` there
waits for `lingerTime + time.Second`, which is 61 seconds. The test ends as soon as main holds the fix, and does not
wait for any process that kiln started. The comment on `scratch` in `docs_test.go` knows of the process, but its cleanup
deletes the folder once, and ignores an error.

## What should happen

Once the test has ended, nothing that it started still runs, and nothing that it made is left in the temporary
directory.
