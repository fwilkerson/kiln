# kiln's contract tells a session to stop its server with a kill that the sandbox refuses

Found 2026-12-05, while odh's agent files were tailored to run odh's node in a session.

## What happened

`internal/kiln/contract/sandbox.md` tells a session to start a server in one command, and to stop it in a later one:

```text
<command> >"$TMPDIR/app-$KILN_PORT.log" 2>&1 & disown; echo $! >"$TMPDIR/app-$KILN_PORT.pid"
kill "$(cat "$TMPDIR/app-$KILN_PORT.pid")"
```

A `claude -p` session ran both lines in odh's checkout, with odh's node as the server and `KILN_PORT` set to 21230.
Its settings file held the `sandbox` object that `settings` in `internal/claude/settings.go` writes, with
`allowLocalBinding` and `allowAllUnixSockets` true. The first line started the node, and a later command's `curl`
got a 200 from it. The `kill`, in a command after that, printed:

```text
(eval):kill:1: kill 65986 failed: operation not permitted
```

The node still answered after the `kill`. Claude Code runs each command in a sandbox of its own, and that sandbox
lets a process signal only a process that the same command started. A build of odh's pages met the same refusal on
2026-12-04, and odh's `frontend` agent file recorded it.

So a session that follows the contract cannot stop its server. It cannot start the server again on the same port
either, to see a change to the code. The server holds its ports until the run ends, when kiln kills it.
`TestRunSessionEndsServer` holds that kill, and it passes.

## What should happen

The contract shows a session a way to stop its server that works in the sandbox, and shows no `kill` in a later
command.

One way works today, and odh's `tools/node.sh` uses it. The command that starts the server also starts a loop. The
loop waits while a file exists, then kills the server. A later command removes the file. The loop belongs to the
command that started the server, so the sandbox lets it send the signal. On 2026-12-05, a session under the settings
above stopped odh's node this way, and started it again on the same port.

The contract still says that `pkill`, `pgrep` and `ps` fail, and that kiln kills each server when the run ends.

## How to see it

No test in the repository runs Claude Code's sandbox, so `go test` cannot show the refusal. To see it, write a
settings file with the `sandbox` object that `settings` writes. Run `claude -p --settings <file>` with
`KILN_PORT` set, and ask it to run the contract's two lines as two commands, with `sleep 300` as the server. The
second command prints "operation not permitted".
