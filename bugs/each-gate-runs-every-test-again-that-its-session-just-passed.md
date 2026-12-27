# Each gate waits for every test again, though its session just passed them on the same code

Go keeps the result of a package's tests, and answers from it while the code and all that the tests read stand. The gate
never gets such an answer after a session's own run. On 2026-12-27, twelve gates in a row took 11 to 16 seconds, all but
one that ran right after another gate and took 0.9. `CLAUDE.md` promises about 5.

Go keys a result on each variable that the tests read, and each package here with tests reads `PATH`. Claude Code puts a
directory of its own on the `PATH` of the commands that a session runs, with another name for each session, as in
`~/.claude/rm-guard/0b34ca0d949feb1aa2f71a3d98b19bbf`. A hook of the session, and so the gate, runs without it.

Seen in a clone at 316df6a, with `mise run --locked test` each time and nothing changed in between. The machine was
busy, so only the counts are exact:

```text
with the PATH of a session's commands   3.1s   7 of 7 from the cache
with the PATH of its hooks             20.4s   0 of 7
the same again                          3.1s   7 of 7
with the PATH of its commands again    19.4s   2 of 7
```

`lefthook.yml` already takes git's own directory off the `PATH` for the same reason. It does not know this one. A second
session does not get the results of the first either.

Tests that passed in a session, at a commit hook, in a terminal or in a gate should count for each of the others, as
long as the code is the same. A session should keep that directory on its `PATH` for all else, since it guards `rm`.
