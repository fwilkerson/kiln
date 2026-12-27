# kiln init succeeds where kiln cannot work, and later errors do not say why

A review followed the README as a newcomer, and tried what a newcomer's Mac may hold:

- Many projects have git ignore `.claude/`. Then `git add .kiln .claude` adds no plugin, so no worktree has it. The job
  says that Claude Code does not trust the folder, and to trust it does not help. The same goes for a plugin that nobody
  committed.
- `kiln init` succeeds in a submodule, beside a bare repository, where the main branch has another name, and before the
  first commit. Each later command then fails with git's own words.
- With only `kiln.json` missing, `kiln init` ends in a raw "file exists". So does `kiln add` of a monitor that is there.
- `every: 0`, `every: -1h` and `between: 1-6pm` are accepted. A monitor file with no settings is refused, though each
  setting is optional. One named `café.md` is ignored without a word.
- Nothing says to run `kiln init` again after an upgrade, and kiln does not tell its version.

A newcomer should hear what is missing, in kiln's words, at the first step that cannot work.
