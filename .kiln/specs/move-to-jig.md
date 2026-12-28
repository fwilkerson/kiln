# kiln takes its style, its checks and its commit hook from jig

## Goals

- kiln follows the same rules as the developer's other Go projects, and an upgrade of [jig][jig] brings it the next
  ones. jig follows on practices, whose `go tool style` leaves kiln with this.
- kiln keeps no copy of what jig does: the test task with its fixed environment, the fix of staged files in the commit
  hook, and the tests of both.
- The gate stays fast. Today it takes 1 to 2 seconds where the session just passed the same content.

## Acceptance tests

### 1. The code follows jig

- **Given**: main with this work, and nothing in any cache.
- **When**: the gate and CI run `go tool jig check`, and kiln's own checks beside it.
- **Then**: all pass, and nothing of practices is left in the repository.

### 2. The gate runs no test again

- **Given**: a session that passed the tests in its own worktree.
- **When**: the gate runs on the same content in kiln's checkout, with the environment that the gate has.
- **Then**: every test comes from the cache, and the gate takes less than 4 seconds.

### 3. A commit is fixed, or stops

- **Given**: a clone with the hooks.
- **When**: someone commits a Go file with wrong spacing and order, a part of such a file, one by its path, and a change
  to `plugin/`.
- **Then**: what is committed is right, or the commit stops and says what to do. What was not staged stays where it was.
  The copy of the plugin in `.claude/skills/kiln/` still goes with the commit.

### 4. Nothing else changed

- **Given**: the tests as they are before this work, but for those of what jig replaces, and `mise run journeys`.
- **When**: they run on the finished code.
- **Then**: all pass. The report names each test that left, and each change to code that is more than layout.

### 5. The new layout hides no history

- **Given**: the commit that brings the new layout.
- **When**: `git blame` runs with the project's `.git-blame-ignore-revs`, and the agent `architect` counts which files
  change often.
- **Then**: both pass over that commit. Only the blank lines that it added still name it, since no older commit has
  them. The architect's text ships to every project, so it speaks of such a file in general.

## Constraints

- **Decision**: the new layout comes from the tools alone, in a commit of its own.
- **Decision**: no rule is worth code that reads worse. For each finding that the tools do not fix by themselves, report
  what the rule asked for, and whether the code is better for it. Where it is not, leave the code as it is, silence the
  finding there, and name the rule and the place. Do the same for a kind of automatic change that makes code worse. jig
  then decides on the rule.
- **Decision**: `CLAUDE.md` says how to run the tests, and which results the gate takes. Keep that true, and as short.
- **Fact**: `go run github.com/fwilkerson/jig@v0.2.1 init` writes jig's config, and lists what is left to do by hand. A
  task of the same name in `mise.toml` hides jig's. `go doc github.com/fwilkerson/jig` tells the rest.
- **Fact**: on a clone of 37ad36d, `go tool jig fix` changed 80 files, with 1,060 lines more and 61 less, and left 4
  findings. A check with all tests in the cache took 2.4 seconds in another folder with another environment.
- **Fact**: a commit gets another ID where kiln has to rebase it. Nothing else is at work, so main should stay still.
  Name the ID that the commit has on your branch. The coordinator checks it after the landing.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.

[jig]: https://github.com/fwilkerson/jig
