# kiln

kiln maintains a codebase from the developer's laptop. It builds the specs they approve, fixes the bugs that get filed,
and runs checks on a schedule. Each piece of work is a Claude Code session in a tab of the terminal Rex, in a worktree
of its own, and lands on main once it passes.

You own this code and its design. The developer decides what kiln is for, and has a say in how it feels to use.

`go doc ./internal/landing` tells how work gets from a session to main.

## What the code does not say

- **Less is better.** Rex runs the sessions and Claude Code does the work, so kiln holds only what neither has. Look
  there before you build something. When one of them gains what kiln does, delete kiln's.
- **What kiln decides knows nothing of how Rex or Claude Code work.** When work lands, and whom it waits for, is kiln's
  own and changes slowly. What those two send, draw and take changes with their releases. So each has one package that
  translates it into kiln's words.
- **`ARCHITECTURE.md` says where things go.** Read it before you add a file, a type or an exported name.
- **What must hold is code, and the rest is the session's to judge.** The gate and the
  landing never take a model's word. The text in `plugin/` tells a session what the work is for and what only kiln
  knows, and trusts it with the rest.
- **`plugin/` and `internal/kiln/monitors/` ship to every project**, so they name nothing of this one. `kiln init`
  copies `plugin/` to a project's `.claude/skills/kiln/`, over what is there.
- **Nothing stays compatible before 1.0**, which the developer declares. Change a key, a file or a format outright, with
  no migration and no trace of the old form.
- **The gate takes about 3 seconds where the commit ran the tests on the same code**, and else about 25. A test earns
  its place where it alone fails once something breaks that a user would miss: break the code, and see. Its time goes to
  starting git, so take a repository from `fixture.Copy`, and run side by side with `t.Parallel`.
- **Read a declaration, and not the file around it.** `go doc -u -src ./internal/kiln Repo.Land` prints one with its
  comment, and `go doc -u ./internal/kiln` lists what a package holds. Read a file whole only to edit it. What you read
  stays in your context, and is paid for again with each request.
- **Run the tests with `go tool jig test`.** The commit takes its results, and runs only what changed since. It takes
  none from a plain `go test`, which sees your own environment. The gate runs in a checkout of kiln's own, and takes
  each result of `go tool jig test` from any worktree on this machine, for a package whose code and embedded files are
  the same. So have a test read a file of this repository from an `embed.FS`, as `files.go` does. A result counts in one
  checkout alone where the test opens such a file by its path, or changes its folder. A commit with such a test fails.
- **The tests start neither Rex nor Claude Code**, and CI runs them on Linux, though kiln itself is for macOS.
  `mise run journeys` takes kiln through what its users do most in the real ones, in seconds and with no tokens. A
  journey is added only where a break got past everything else. To see another change work, build kiln, run `kiln init`
  in a scratch repository, and start a job there. That costs real sessions.
- **Try the board as its user does**, through Rex. `rex run --focus=false -- kiln` opens it in a tab, `rex send-key`
  presses a key, `rex send $'\e[<65;20;25M'` turns the wheel down over column 20 and line 25, and `rex capture` reads
  the screen. Forty of those events in a row are what one gesture on a trackpad sends.
- **You may try kiln in the developer's own Rex, but leave nothing of it open.** Before you end, close each tab and
  session, and stop each Rex server, that you or the kiln under trial opened, such as the tabs of its jobs, and nothing
  else: the developer's tabs and those of other jobs are in the same Rex. `kiln drop <job>` ends a job with its tab, and
  `kiln off` the monitors, which would open more. One job left 68 Rex servers with 2.7 GB running and did not say so.
- **Commits** are [Conventional Commits](https://www.conventionalcommits.org), with a subject under 72 characters and a
  body that says why. The commit hook runs the checks in `lefthook.yml`, so they need no run before it. Leave pushing to
  the developer and to the session that coordinates with them.
