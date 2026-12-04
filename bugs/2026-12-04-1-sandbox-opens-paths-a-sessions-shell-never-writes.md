# kiln opens the paths of writablePathCommands as its own environment prints them, not as a session's shell does

Found 2026-12-04, in a review of the monitors' runs on kiln and on odh.

## What happened

kiln's `kiln.json` held `"writablePathCommands": ["go env GOCACHE GOMODCACHE"]`. `Repo.printed` in
`internal/kiln/sandbox.go` runs each command with `sh -c`, in the environment kiln has. The launchd job that
`kiln monitor install` writes gives kiln only `PATH` and `TMPDIR`. There, `go env GOMODCACHE` prints
`~/go/pkg/mod`, and the sandbox opens that path.

A session's shell commands run in the developer's shell, zsh. zsh reads `~/.zshenv` before each command, and that
file exports `GOPATH`. So a session's `go` writes to `~/.local/share/go/pkg/mod`, which the sandbox never opened:

```text
open /Users/dev/.local/share/go/pkg/mod/cache/download/charm.land/bubbles/v2/@v/v2.2.2.lock: operation not permitted
FAIL	github.com/fwilkerson/kiln/internal/kiln [setup failed]
```

The deps monitor landed new module versions on 2026-11-28. For two days after, no monitor's session could compile.
Five fixes landed while their sessions' test commands failed this way, since the gate runs outside the sandbox. A
`kiln fire` from a terminal has the shell's environment already, so no spec's build showed the bug.

## What should happen

kiln runs each command of `"writablePathCommands"` in the environment that a session's shell gives a command. kiln
starts the shell that `SHELL` names in kiln's environment, or `/bin/zsh` when that environment has no `SHELL`. That
shell runs the command with `sh -c`. So the shell reads the startup files it reads before any command, such as
`~/.zshenv`, and the command is still an `sh` command. The sandbox then opens the paths that the command prints in
a session.

The gate's commands, a monitor's scripts and the `notify` program run as they do today.

`docs/reference.md` "allowedHosts, allowUnixSockets, writablePathCommands and mcpServers" says these commands run
with the environment kiln has. That sentence changes with the fix. The doc of `WritablePathCommands` in
`internal/kiln/config.go` stays as it is: it says kiln runs each command with `sh -c`, which stays true, and it
feeds `.kiln/generated/`, which only `kiln init` writes.

## How to see it

In a test of `internal/kiln`, give kiln a home whose `.zshenv` holds `export CACHE=/tmp/from-zshenv`. Give kiln an
environment with `SHELL=/bin/zsh` and no `CACHE`, and a `kiln.json` with
`"writablePathCommands": ["echo \"$CACHE\""]`. The launch of a session then holds no writable path, where it should
hold `/tmp/from-zshenv`.
