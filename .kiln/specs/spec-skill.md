# /kiln:spec writes a spec, as /kiln:bug files a bug

## Goals

- The skills with which a developer hands over work are named for what they hand over: `bug`, `task` and `spec`. The
  board, `kiln build` and the README say "spec" already, and only the skill was called `shape`.

## Acceptance tests

### 1. The new name

- **Given**: a project that this kiln set up.
- **When**: the developer types `/kiln:spec refunds` in Claude Code.
- **Then**: it does what `/kiln:shape refunds` did.

### 2. A project from before

- **Given**: a project with the plugin of an older kiln.
- **When**: the developer runs `kiln init` there.
- **Then**: it holds `/kiln:spec`, and no `/kiln:shape` beside it.

### 3. Every text

- **Given**: the README, `kiln help`, the board and the plugin.
- **When**: someone looks for how to write a spec.
- **Then**: each names `/kiln:spec`, and none `/kiln:shape`. Where "shape" is an ordinary word, as in "the shape of the
  code", it stays.

## Constraints

- **Decision**: no alias and no note of the old name, since nothing stays compatible before 1.0.
- **Decision**: only the developer starts the skill, as today.
- **Limit**: what the skill has a session do stays as it is. Its text may change where it leans on the old name.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
