# Have sessions clean up what they open in Rex

## Goals

- A session that works on kiln knows from `CLAUDE.md` that it may try kiln in the developer's own Rex, and that it
  closes what it opened there before it ends: each tab, each session, and each Rex server that it started.
- The reason: on 2026-12-28, a job left 68 Rex servers with 2.7 GB running and did not say so. They were found by chance
  half a day later.

## Acceptance tests

- `CLAUDE.md` says so in a sentence or two, with the reason, where it tells how to try kiln and its board.
- It says too that this covers what a kiln under trial opens, such as the tabs of the jobs that it starts, and not only
  what the session opened with `rex` itself.
- It is clear that only what the session itself opened gets closed. The developer's own tabs and those of other jobs are
  in the same Rex.

## Constraints

- The developer decided that sessions go on using their Rex, since it helps them test. So forbid and block nothing.
- Change `CLAUDE.md` alone. `plugin/` goes to every project, and only this one tries things in Rex.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
