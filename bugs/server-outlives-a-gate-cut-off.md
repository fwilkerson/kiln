# A server that a gate started through another script runs on after kiln cuts the gate off

When a gate or a monitor's check reaches its time limit, or kiln is killed during it, kiln ends what the command
started. It misses a program in a process group of its own once the program that started it has exited. Such a server
keeps running, and may hold its port when the next gate starts.

## How I saw it

I called `shell.Run` in `internal/shell` with this command, and ended its context after a second:

```sh
bash -c 'set -m; sleep 47 & echo $! >pid'; sleep 48
```

`Run` returned `context canceled`, and `kill -0 $(cat pid)` still found the `sleep 47`. Without the inner `bash -c`,
the same `sleep` ends.

`endAll` in `internal/shell/end.go` finds the command, its group, and the children of those. The inner bash is gone by
then, so the `sleep` has process 1 as its parent, and its group is not the command's. `EndLeftovers` uses `endAll` too,
so from the code the same holds after kiln was killed. I did not try that.

It was so before `internal/shell` was split from `internal/kiln`.

## What should happen

Once kiln has cut a command off, or cleaned up after a kiln that was killed, nothing that the command started runs.

This is not about a command that ends by itself: what that leaves running stays, on purpose for now.
