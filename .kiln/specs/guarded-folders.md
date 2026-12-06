# Spec 24: A session never makes macOS ask the developer for access

Status: Proposed

## Overview

A session's shell command may read any folder of the developer's home but kiln's own. macOS guards some of those
folders, and asks the developer before a program reads one. It names kiln as that program, since kiln started the
session. So a prompt appears on the developer's screen during a build that nobody watches.

What showed the need, in odh on 2026-12-05:

- The `frontend` agent of the `bugs` monitor's fix, build `kd57skg5izla`, saved a screenshot and could not find it.
  It ran `find /` for the file's name.
- macOS showed the prompt `"kiln" wants to access files managed by "iCloud Drive"`. It also showed the notification
  `Data Access Blocked: "kiln" tried to access your data from other apps`.
- The session's `settings.json` denied its commands only kiln's checkouts, kiln's folder in the git directory, and two
  folders of transcripts.
- odh's agent file now tells the agent to search only its checkout, since odh's commit `bbe93f7`. No rule of kiln's
  stops another agent's command.

## Goals

- No session that kiln runs makes macOS show the developer a prompt or a notification about access to their files.

## Non-goals

- A sandbox for the gate's commands, which run outside a session.
- A change to which hosts a session reaches.

## Open Questions

1. Whether a path in the sandbox's `denyRead` stops the prompt, or macOS asks before the sandbox refuses the read.
   Only a run on a Mac shows it, and that run shows the developer a prompt when the sandbox does not stop it.
2. Whether kiln denies a list of the folders macOS guards, or denies the developer's home and opens what a session
   needs. A session needs its checkout, the toolchain's folders, and the paths that `writablePathCommands` prints.
3. What kiln does for a repository that lies in a guarded folder, such as `~/Documents`.

## Acceptance tests

### 1. A command that reads the whole home shows the developer no prompt

- **Given**: a spec whose build session runs a command that reads every folder of the developer's home.
- **When**: the developer runs `kiln fire`.
- **Then**: the session's settings deny its commands each folder that macOS guards with a prompt.

## Technical Plan

- `blinds`, in `internal/kiln/checkouts.go`, lists what each session may not read. `internal/claude/settings.go`
  writes that list as `sandbox.filesystem.denyRead`.
- The rest waits on the Open Questions, and on a session that shapes this spec.

## Alternatives Considered

### Tell each project's agents to search only their checkout

- **Pros**: No change to kiln. odh's `frontend` agent has the rule now.
- **Cons**: It is guidance, which one command of any agent breaks. Each project has to write it.
- **Reason for Rejection**: The guide prefers a design that makes the mistake impossible to a rule against it.
