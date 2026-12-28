# kiln is released with one command

## Overview

A release of kiln takes several steps by hand: push main, wait for CI, tag, push the tag, and look whether the files
came. `go tool jig release <version> <notes file>` does all of that, and goes on where it stopped. A workflow on GitHub
builds kiln's files now, and creates the release itself, which clashes with jig.

jig v0.6.0 has a project build the files of its release, with the mise task `build-release`.
`go doc github.com/fwilkerson/jig` states what it takes. This task raises jig to that version.

## Goals

- Whoever releases kiln runs that one command, and knows at its end that the published kiln works.
- A release has its files from the moment that anyone can see it.
- The notes of a release are what its author wrote.

## Non-goals

- New names for the files, or another line in the README to install kiln.

## Acceptance tests

### 1. The files

- **Given**: a commit with the tag of a version.
- **When**: jig runs `mise run build-release <version> <folder>`, in a clean checkout of that tag.
- **Then**: the folder holds the two archives and the checksums that a release has today, and the kiln in them names
  that version.

### 2. The published kiln works

- **Given**: a published release, which is the latest one.
- **When**: jig runs the task `try-release` with its version.
- **Then**: the task gets kiln in both ways that the README has: the archive, whose sum it checks, and `go install`,
  where Go checks it. It passes only if each kiln names this version and sets up a new project.

## Constraints

- **Decision**: the laptop builds the files. GitHub is slower and often less reliable, and gains us little.
  `.github/workflows/release.yml` goes. CI runs the same checks on Linux for each push to main, and jig waits for them.
  The comment in `ci.yml` that names `release.yml` changes with it.
- **Decision**: the task that tries a release is Go with tests, and starts neither Rex nor Claude Code.
- **Decision**: the journeys still run as the tag is pushed.
- **Limit**: the build publishes nothing. The first real release shows the rest.
