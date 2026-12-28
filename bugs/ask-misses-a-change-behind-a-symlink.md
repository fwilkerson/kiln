# "ask" misses a change behind a symlink, and it lands unseen

A developer names a folder in `"ask"` to see each change to it first. Where that name is a symlink in the repository, or
`.claude/` holds one, work that changes the files behind it lands at once. The board does not warn. For `.claude/` that
needs no setting at all, and it holds what sessions are told to do.

## How it was seen

Throwaway tests at 4f5cbfd. Both works landed with no accept and no word:

- `"ask": ["billing2/"]`, where `billing2` is a committed symlink to `internal/billing`. The work changed
  `internal/billing/charge.go`.
- `.claude/skills/ours` is a committed symlink to `skills/ours`, as a project does that keeps its skills elsewhere. The
  work changed `skills/ours/SKILL.md`.

`under` in `internal/kiln/guard.go` compares the names in the diff with those in `"ask"`, and nothing else.

## What should happen

Work waits for the developer where it changes what a sensitive name stands for on main, also through a symlink there.
That holds for `"ask"`, `.kiln/` and `.claude/` alike. A symlink that leads out of the repository changes nothing about
that, and does not stop other work.
