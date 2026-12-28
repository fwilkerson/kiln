# A commit overwrites an untracked file with no word of it

Whoever has an untracked file where the hook of this repository writes one loses what it held. git never had it, so
nothing brings it back. The comment on the job `fix` in `lefthook.yml` says that a file with other changes that are not
staged stops the commit before anything has changed.

## How I saw it

At 4d52066, in a scratch clone with the hooks of `lefthook.yml`:

1. I wrote `plugin/agents/new.md` with the text `staged text`, and staged it.
2. I wrote `.claude/skills/kiln/agents/new.md` with the text `my own untracked words`, and did not stage it.
3. `git commit -m "feat: agent"` succeeded. The second file then held `staged text`, and was part of the commit.

The job learns which files are not staged from `git diff --name-only`, which lists no untracked file. It takes an
untracked file at a place that the job `fix` writes to, so in practice one in `.claude/skills/kiln/`.

## What should happen

The commit stops before it changes anything, and names the file, as it does for a tracked file with changes that are not
staged. Where the untracked file holds just what the hook would write, the commit goes through.
