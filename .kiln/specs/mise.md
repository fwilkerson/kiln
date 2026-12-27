# Work on kiln through mise, and check the workflows

## Overview

Whoever works on kiln, a developer, a session or CI, gets the same tools at the same versions from mise, and runs each
check as a mise task. Today the versions come from whatever each machine holds, the tasks need a second tool, and CI
spells out its own commands. The three workflows in `plugin/workflows/` are JavaScript that nothing checks before a
session runs it, so a misspelled option shows only once it has cost a run, and their style is whatever each author
left. A type check and a linter find such mistakes in the gate, and a formatter settles the style.

## Goals

- With mise installed, a fresh clone needs no other tool installed by hand to run every check.
- The commit hook, the gate, CI and a developer at a terminal run the same tasks, with the same versions.
- A mistake in a workflow that types can show, such as a misspelled option or name, fails the commit and the gate.
- So does a mistake that such a script invites: a call to what Claude Code's sandbox lacks or refuses, such as
  `fetch` or `Date.now()`, a list of running agents where `parallel` takes functions, or a variable that nothing uses.
- The gate, CI and one task at a terminal run every check on every file, Go style and the copy of the plugin in
  `.claude/skills/kiln/` included, and change nothing. The hook runs the checks of the staged files, and repairs style
  and the copy, so that one commit holds the same text in both.
- No commit passes unchecked because the hook found no lefthook. It runs the one that `mise.toml` pins, or it fails and
  says why.
- The workflows have the style that most JavaScript has, which the commit hook applies by itself, as it does for Go.
- Nothing comes from npm.

## Non-goals

- Code in kiln that knows mise. `kiln init`, the shipped monitors, and how a user installs kiln stay as they are.
- Another tool for git hooks. lefthook stays, and mise installs it.
- Workflows written in TypeScript, and any step that builds them.
- A new formatter or linter for any file but the workflows.
- A check of the fields of an agent's answer or of `args`, such as `found.bgus`.
- A monitor that raises the pinned tools and looks for known vulnerabilities. It comes later, as a spec of its own.

## Acceptance tests

### 1. A fresh clone

- **Given**: a Mac with mise, and without Task, lefthook or TypeScript of its own.
- **When**: someone clones kiln and follows "Work on kiln" in the README.
- **Then**: every check runs and passes. A commit runs the checks of its files, also from a shell that has `mise` on its
  PATH and not mise's shims.

### 2. A mistake in a workflow

- **Given**: a workflow where the option `schema` of an agent is misspelled.
- **When**: someone commits it, or a job tries to land it.
- **Then**: the commit or the landing is refused, and the output names the file, the line and the misspelled word.

### 3. Style and lint

- **Given**: a workflow with untidy spacing, and another with a variable that nothing uses.
- **When**: someone commits each.
- **Then**: the first is committed in the standard style. The second is refused, and the output names the variable and
  its line. The gate refuses either, and changes no file. It refuses untidy Go and a
  stale copy of the plugin too.

### 4. The workflows still run

- **Given**: the plugin as `kiln init` writes it to a project.
- **When**: a session there runs `kiln:probe` on a spec.
- **Then**: it starts and returns gaps, as before. The plugin holds no file that only the type check needs.

### 5. A job in a worktree of its own

- **Given**: a job that raised a tool to a version that this Mac does not have yet, in `mise.toml` and in the lock file.
- **When**: its gate runs, with nobody at the terminal.
- **Then**: mise installs that version and the gate runs with it. Nothing asks whether to trust a file. Had the job left
  the lock file as it was, the gate would refuse the work and name the command that updates it.

### 6. CI

- **Given**: a push to main, and a pushed version tag.
- **When**: the workflows run on Linux.
- **Then**: they take their tools from the versions this repository pins, and pass. The release holds the same files as
  before. mise itself is the newest release that GitHub's action for it takes, and at least `min_version`.

### 7. Nothing from npm

- **Given**: the finished change.
- **When**: someone reads the pinned tools and their lock file.
- **Then**: no tool comes from npm, and the repository holds no `package.json` and no `node_modules`.

## Constraints

- **Decision**: nothing from the npm registry, directly or through mise, because of its supply chain attacks. This
  covers what this repository pins. The checks never use a tool of the same name from a developer's global mise config.
- **Decision**: pin the newest version that mise offers. The developer's mise holds back releases younger than 7 days,
  so build nothing for that here.
- **Decision**: Go goes up to 1.27.5, in `mise.toml` and in `go.mod`, for the checks and the released binaries.
- **Decision**: a job may change what the gate's tasks run in `mise.toml`, and land without the developer. The review is
  there to catch a weakened check, as it is for a weakened test.
- **Fact**: mise's `npm:typescript` comes from npm. `github:microsoft/TypeScript` is Microsoft's release from GitHub, a
  native binary that needs no Node. Its version 7.1.2 checked the three workflows in 0.1 seconds.
- **Fact**: Claude Code runs a workflow only as plain JavaScript in a `.js` file. Type annotations fail to parse, and
  a script cannot load another file. Source: Claude Code's workflow-authoring skill, and
  <https://code.claude.com/docs/en/workflows>. It publishes no types for `agent`, `parallel` and the other globals, so
  this repository has to declare them.
- **Fact**: a workflow ends in a `return` outside any function, which TypeScript reports as error 1108.
  `// @ts-expect-error` on the line above silences it. The error does not stop the other checks. The comment hides every
  other error of that line too. So a workflow ends in a `return` of one name, and oxlint's rule `no-undef` checks it.
- **Decision**: oxfmt formats and oxlint lints, both native binaries from GitHub. Biome was tried and fails on every
  workflow, clean or not, because of that `return`. In mise, name oxfmt as `aqua:oxc-project/oxc/oxfmt`, since its
  short name takes it from npm. A trial of oxfmt 0.83.0, oxlint 1.98.0 and the type check passed on all three workflows.
- **Decision**: the style is oxfmt's default, with no settings. It is Prettier's, with lines of 100. Today's style is
  only what agents happened to write.
- **Decision**: oxlint keeps its default rules, and adds only what suits a script that directs agents. No rules for
  browsers, frameworks or test libraries.
- **Fact**: in a workflow, `Date.now()`, `Math.random()` and `new Date()` with no argument throw, and there is no Node,
  no browser API and no `import()`. Source: Claude Code's workflow-authoring skill. With `lib` set to `esnext` alone and
  no `types`, the type check refused `fetch`, `process`, `console` and `import('node:fs')` in a trial. oxlint's rule
  `no-restricted-properties` refused `Math.random`, and `no-restricted-globals` refused every use of `Date`, also inside
  a template string. No workflow uses `Date` today, so refuse it whole.
- **Fact**: nothing here finds an `agent()` call that nobody awaits. oxlint's rule for it needs `tsgolint`, whose GitHub
  release holds no binary, so it would have to come from npm.
- **Fact**: oxlint exits with 0 on warnings, which its default rules give, unless it gets `--deny-warnings`.
- **Limit**: formatting changes no text that an agent is told.
- **Fact**: `plugin/plugin.go` embeds all of `plugin/workflows/`, so a file of types there would ship to every project.
- **Limit**: `mise.toml` holds only `min_version`, tools with plain version strings, and tasks, with no template, `env`
  or hook. mise loads such a file without trust, so no command of mise asks for it in a fresh clone. Source:
  <https://mise.jdx.dev/cli/trust.html>.
- **Fact**: `mise run` installs a pinned tool that is missing. A bare `go` through mise's shims fails instead where
  the developer turned automatic installs off, as this one did. So the gate in `.kiln/kiln.json` runs mise tasks.
- **Limit**: the lock file covers Linux on x64, for CI, beside macOS on both chips, whatever the settings of whoever
  raises a tool.
- **Fact**: where the lock file lacks a raised tool, `mise run` rewrites it, and with this developer's settings keeps
  only `macos-arm64` for that tool. kiln refuses a gate that leaves changes, and a session that commits them would break
  CI. With `MISE_LOCKED=1`, mise writes nothing, and fails with a misleading `command not found`.
- **Decision**: the hook, the gate, CI and the README all run mise with `--locked`, which does the same. The task
  `check` first checks the lock file alone, and names `mise run lock` where it is stale. Without `--locked`,
  `mise run check` may rewrite a stale lock file before any task runs.
- **Fact**: the hook that `lefthook install` writes takes any `lefthook` on PATH first. Where it finds none, it prints
  so and exits with 0. The key `lefthook` in `lefthook.yml` replaces that with a command, here
  `mise exec --locked -- lefthook`. Without mise, the commit fails with `mise: command not found`.
- **Fact**: lefthook's `stage_fixed` adds a fix only after the last job. So the hook adds a formatted workflow itself,
  before it copies the plugin. It copies what is staged, so a commit holds no change that the developer left out.
- **Limit**: the gate stays at about 5 seconds. Go keys its test cache on PATH, so the hook and a terminal have to
  give the tests the same one, as `lefthook.yml` explains.
- **Decision**: `Taskfile.yml` goes, with every mention of it as this repository's own. The guess of `kiln init` for
  projects that have one stays.
- **Fact**: a job's worktree lies inside the checkout of main, so mise loads main's `mise.toml` beneath the job's. A
  tool or a task that the job took away would still be there. So the gate sets `MISE_CEILING_PATHS`, which stops that.
- **Decision**: the workflows name the type of a parameter in a comment where tsc cannot tell it. Without that, a list
  of running agents that a loop built would pass.
- **Decision**: the README does not explain mise to those who use kiln. It tells them that `.kiln/kiln.json` holds the
  gate's commands, and those may run any tool.
