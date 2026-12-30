# End what a gate or a check leaves running

## Goals

- Once a command of a gate or a monitor's check has ended by itself, whether it did well or failed, kiln ends all that
  it started and left running. Today `internal/shell` does so only where kiln cuts the command off or was killed itself,
  and its package comment says that a gate has to stop what it starts.
- The reason: a dev server that a gate starts and does not stop runs on for good. It may hold the port that the next
  gate needs, and that gate then fails for a reason that has nothing to do with the work.

## Acceptance tests

- A command starts a program in the background that listens on a port, and ends with 0. When kiln goes on, the program
  is gone and the port is free. The same holds where the command fails, and where the program began a session of its
  own. The developer accepts one exception: a program that came with macOS, began a session of its own and lost the
  program that started it, since macOS hides the mark by which kiln would find it. Nor can kiln end what it has no right
  to, such as a program of root.
- What the command printed, and whether it did well, is what kiln would have seen without this. A leftover neither fails
  a gate that passed nor makes kiln wait for it to end by itself. What it writes into the checkout as it ends counts as
  a change that the gate left, as it does where the gate stops its own server.
- A program that the command did not start goes on, also one that got the process ID of the command after that ended.
- What a cut-off and a killed kiln do today still holds.
- The package comment of `internal/shell` says how it is now, and so does any other text that tells a project to stop
  what its gate starts.

## Constraints

- The developer decided that this holds for each gate and each check, with no setting to turn it off. They know that a
  project can then not start a server in one gate and keep it for the next.
- `internal/shell` already finds and ends all that a command started. Use that, and build no second way.
- The gate of a small change takes about 3 seconds, and the developer cares for that. Say in your report what this adds
  to a command that leaves nothing behind.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
