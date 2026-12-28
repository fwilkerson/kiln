# `kiln coordinate` opens a second tab, and leaves the developer's own behind with nothing in it

A developer who types `kiln coordinate` at a shell in Rex wants the coordinator there, as typing `claude` gives them
Claude Code there. Instead it starts in a new tab, and the one they typed in goes back to its prompt. They now have a
tab too many, and have to close it by hand.

It shows most where Rex types the command itself. The developer's `init.lua` opens each project with two tabs, one that
runs `kiln coordinate` and one that runs `kiln`. The project then has three. So the file has to type
`kiln coordinate && exit`, which closes the first tab as the coordinator's opens.

## How it was seen

In the code of commit ddb1c15. Where no coordinator is open, `openCoordinator` in `internal/kiln/coordinate.go` always
goes through `openTab`, which runs `rex run` or `rex new`. It does not ask whether the command was typed in a tab of
Rex. What it prints says the same: `coordinates this project now, in a tab of its own`, or
`goes on where it was cut off, in a new tab`.

## What should happen

Typed at a shell in a tab of Rex, `kiln coordinate` runs the coordinator in that same tab, and opens no other. That
holds for a new coordinator, and for one that goes on after a restart cut it off. All else that kiln does with a
coordinator works there as it does now, such as `C` on the board and the news of jobs.

Once the coordinator ends, the developer is back at the prompt of that shell, as after `claude`. Where nobody typed the
command at a shell, such as an agent that runs it, it opens a tab as it does now.

Where the project's coordinator is open already in another tab, the command still goes to that one, and starts no
second.

The spec `coordinator` had asked for a tab of its own. The developer has seen that since, and on 28 December 2026 asked
for the original tab instead.
