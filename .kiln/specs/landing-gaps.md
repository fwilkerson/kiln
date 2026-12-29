# Tests for three rules of landing that nothing guards

## Goals

- Each of these breaks makes a test fail. Today none does, though the code is right. The developer wants them guarded,
  since these rules decide what lands without them seeing it.

  1. `changeToAccept` in `internal/landing/guard.go` asks for the sensitive names at `j.Moved` alone, and not at
     `j.Base` too. Work that takes away a symlink and changes what was behind it may then land with nobody asked.
  2. `Removal` in `internal/git/git.go` runs without `--first-parent`. Its comment says that a merge counts for all that
     it brought.
  3. `unread` in `internal/landing/land.go` goes by what the session read alone, without `is == was[file]`, which is
     what the job's branch holds. Main may then lose a spec that nobody built, or a bug that nobody fixed.

The job `test-layers` found them on main at ae24cc4, by breaking the code and running all tests.

## Acceptance tests

- For each of the three, make the break, and a test fails that says what a user would lose. Undo it, and all tests pass.
- Each is proved in the lowest package that can show it. It is a case of a test that exists wherever one fits.
- The report names each break and the test that caught it.

## Constraints

- Only tests and their helpers change, and no code that ships.
- If you find that a break changes nothing that a user could notice, write no test for it. Ask the developer whether
  that part of the code can go.
- If a test shows that the code is wrong today, that is a bug: file it with `/kiln:bug`.
- This needs no paid sessions.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
