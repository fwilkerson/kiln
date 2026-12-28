# zsh completes kiln's commands and the names they take

## Overview

kiln's commands take names of specs, monitors and jobs. The developer types them in full, and a job's name can have 48
characters.

## Goals

- In zsh, the tab key completes each command of kiln, with the line that `kiln help` has on it.
- After a command it completes the names that this command can take now, and no others.
- Whoever installs kiln learns in the README how to turn this on, with one line for their `.zshrc`.

## Non-goals

- Other shells.

## Acceptance tests

### 1. A command

- **Given**: a zsh with the line from the README.
- **When**: someone types `kiln ` and presses tab.
- **Then**: they see the commands, each with what it does.

### 2. A name

- **Given**: a project with two specs, of which one has a job at work, another job that waits to be accepted, and a
  monitor that is on.
- **When**: someone presses tab after `kiln build`, `kiln accept`, `kiln drop`, `kiln say`, `kiln wait`, `kiln run`,
  `kiln on`, `kiln off` and `kiln add`.
- **Then**: each offers what that command can act on, such as only the job that waits for `accept`. A spec that is not
  committed yet counts for `build`.

### 3. Outside of a project

- **Given**: a folder that is in no git repository.
- **When**: someone presses tab after `kiln build`.
- **Then**: nothing is offered, and no error is drawn into the prompt.

## Constraints

- **Decision**: the names come from kiln itself, so that a new command or a new rule needs no second place to know of
  it.
- **Limit**: a press of tab feels immediate, also with a job at work.
- **Limit**: tests start neither Rex nor Claude Code. Show the rest in a real zsh.
