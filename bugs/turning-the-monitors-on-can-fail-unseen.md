# kiln on can fail without the developer seeing it

This comes from reading `internal/kiln/schedule.go`. Nobody has run it.

- `On` needs `~/Library/LaunchAgents`, which a new account may lack.
- If launchd refuses, the file stays, and the board says that the monitors are on. `Off` then gives up before it
  deletes the file.
- A login shell such as fish does not take `$0`.

After `kiln on`, the monitors should run, or the developer should hear why they do not. After `kiln off`, nothing of it
should be left. Try this with a stand-in for launchctl and a home directory of its own, since the developer's launchd is
in use.
