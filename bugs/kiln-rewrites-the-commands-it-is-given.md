# kiln rewrites the commands of a gate and a check, and refuses some that the shell runs

Since `1d14d14`, kiln parses each command of the gate, and each monitor's check, and puts code of its own around every
command that writes to a pipe (`spare` in `internal/kiln/repo.go`). So what runs is not what the developer wrote:

- `((echo a); echo b)` prints two lines with `sh -c`. kiln fails it with "kiln cannot read the command: 1:8: not a valid
  arithmetic operator: `a`", though it holds no pipe.
- In a file that the command sources, a pipe that is cut off early still fails, unlike the same pipe in the command
  itself.
- The rewriting took a shell parser as a new dependency, and four corrections in its own review. Whoever has to find out
  why a gate fails now has to know of it.

It came with the fix of a real problem: `go test ./... | tee test.log` passed while tests failed. That must go on to
fail.

kiln should run a command as the developer wrote it, and neither parse nor change it. A failure anywhere in a pipe
should still fail the gate or the check. Where that also fails a harmless command, such as one that `head` cut off, it
is enough that kiln says so clearly and the README tells what to write instead. Less code is worth more here than
covering every case.
