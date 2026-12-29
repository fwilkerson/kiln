# Test the rules of git and landing where they live

## Goals

- The rules of git and of landing are tested in the packages that hold them, and no longer only through the board. The
  developer wants each behavior proved by the cheapest test that can prove it, and to find that test beside the code.
- The tests of the board prove what the board shows and does.
- `internal/kiln/hook_test.go` has one helper where it now has nearly the same one five times.

What a trial found, and the coordinator checked by breaking the code, on main at 23cbd3c:

1. `internal/board/land_test.go` takes about 110 of the 134 seconds of processor time of its package. These tests in it
   never look at the board, and take about 30:
   `TestAReportThatChangedIsReadBeforeItGoes`, `TestASpecThatChangedIsReadBeforeItGoes`,
   `TestMoreWorkIsJudgedBesideAnEditedSpec`, `TestMoreWorkLandsOnceTheReportWentWithTheJob`,
   `TestMoreWorkWaitsOnceTheDeveloperWithdrewTheSource`, `TestNoSettingHidesAChange`, `TestSensitiveWorkGoesByMain`,
   `TestSensitiveWorkWaitsByAnyPathOfTheDisk`, `TestWorkBehindANewSymlinkIsNamed`, `TestWorkOnAnyNameLands`.
   Yet nothing else fails where `diffArgs` loses `--text` or `wholeModules`, where `changeToAccept` goes by `j.Base`
   alone, or where a build may not change its own spec.
2. `TestSensitiveWorkWaitsBehindASymlink` repeats others. With no symlink followed, `TestSensitiveBehindASymlink` in
   `internal/settings` and three more tests of the board fail too.
3. `internal/kiln/hook_test.go` defines `hears` in five tests, each a little different.

## Acceptance tests

- `TestNoSettingHidesAChange` is in `internal/git`, and the cases of `TestSensitiveWorkWaits` are in
  `internal/landing`. The board keeps one case that shows which file the work waits for.
- Each other test of the list under 1 is in the lowest package that can prove the same. One that has to stay says why in
  the report.
- `TestSensitiveWorkWaitsBehindASymlink` is gone.
- One `hears` serves all the tests of `hook_test.go` that need one.
- Nothing less is proved. For each test that moved, changed or went, break the code that it guards, and see that a test
  fails. The report lists what you broke and which test caught it.
- The report tells the processor time and the lines of these tests before and after.

## Constraints

- Only tests and their helpers change, and no code that ships. Where a rule cannot be tested lower without a change to
  that code, ask the developer.
- Judge each test on what it proves. A move that needs a second large stand-in for a project is no gain: say so in the
  report, and leave the test where it is.
- `uncached-go` is built at the same time, in `internal/kiln/monitors/`, the README and what its check needs. Leave
  those alone.
- This needs no paid sessions.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
