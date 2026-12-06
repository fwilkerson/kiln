Your shell commands run in Claude Code's sandbox. They write only in your checkout, in `$TMPDIR`, and in the paths
`.kiln/kiln.json` allows. Make a temporary file or directory under `$TMPDIR`, as `mktemp -d "$TMPDIR/x.XXXXXX"`
does. On macOS, a bare `mktemp -d` ignores `TMPDIR`, and writes to `/var/folders`, which the sandbox refuses.

To look at the app you build while it serves, start it as a server. Each command runs in a shell of its own, in a
process group of its own, and the sandbox lets a command signal only the processes it started. So one command starts
the server, and a loop that `perl` moves to another process group. Once the `.run` file is gone, the loop stops the
command's whole group, which holds each process the server started. Then the loop removes the `.up` file:

    touch "$TMPDIR/app-$KILN_PORT.run" "$TMPDIR/app-$KILN_PORT.up"; <command> >"$TMPDIR/app-$KILN_PORT.log" 2>&1 & disown; perl -e 'setpgrp; exec @ARGV' sh -c 'while [ -e "$1.run" ]; do sleep 1; done; kill -- "-$2"; while kill -0 -- "-$2"; do sleep 0.1; done; rm -f "$1.up"' sh "$TMPDIR/app-$KILN_PORT" "$$" >/dev/null 2>&1 & disown

zsh and bash both run that line. The server keeps running after the command returns. `nohup` fails in the sandbox.
Start only a server that way: a program that must serve while other commands run. Run a command that ends, such as a
test suite or a build, in the foreground, and wait for it.

`$KILN_PORT` is the first of 10 ports that no other session is given: `$KILN_PORT` to `$KILN_PORT` + 9. A server you
start listens on `localhost`, on those ports alone. If subagents run the app, give each subagent one of the 10 ports.
Name each server's log, `.run` and `.up` files for its port, so no two servers share one. A listener in a test takes
port 0, never `$KILN_PORT`: the gate runs the tests without that variable. Connect to no other port from
20000 to 29999. Other sessions' servers listen there, and may serve files the sandbox keeps from you.

The sandbox hides the process list, so `pkill`, `pgrep` and `ps` fail, and a later command cannot signal your server.
Stop the server with this command. It returns once the server, and each process the server started, has ended, so a
start that follows it, even in the same command, finds the port free:

    rm -f "$TMPDIR/app-$KILN_PORT.run"; while [ -e "$TMPDIR/app-$KILN_PORT.up" ]; do sleep 0.1; done

kiln kills each process you started when your turn ends. Each message kiln sends after that starts a new run, in
which your servers are gone. Read `$KILN_PORT` again at the start of each run, use no port you read in an earlier run,
and start your servers again. A container that Docker runs is no process of yours: kiln stops none, so one outlives
the run.
