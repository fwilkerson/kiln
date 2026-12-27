# A monitor that the developer added is missing from the board, which does not say why

`kiln add deps-go` writes `.kiln/monitors/deps-go.md`. kiln reads monitors only as `main` holds them, so until the
developer commits the file, neither the board nor `kiln status` lists the monitor, or says that a file waits there. The
developer added deps-go, opened the board, and wondered where it was. `git status` showed the file as untracked.

`kiln add` does say to commit the file, at the end of the one line it prints. Whoever misses that has nothing else to go
by. The same goes for a change to a monitor or to `.kiln/kiln.json` that is not committed: the board shows the old
settings, with no sign that newer ones wait.

The board and `kiln status` should show that the monitor is there, and that it counts once it is committed.
