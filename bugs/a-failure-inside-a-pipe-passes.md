# A gate or a check whose command fails inside a pipe passes

kiln runs each command of the gate, and each monitor's check, with `sh -c`. The status of a pipe is that of its last
command. So the gate `go test ./... | tee test.log` passes while tests fail, and the work lands. A check such as
`mytool scan | sort` finds nothing where `mytool` is not installed, and the monitor shows as healthy.

Work should land only where every command of its gate did well, and a check that could not look should show as broken.
One like `git log | head -1` should go on to work.
