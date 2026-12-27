# The job that raises a Go module is named only for its major version

The monitor `deps-go` found `charm.land/bubbletea/v2`, and the board lists the job as `deps-go-v2`. The name says
nothing of the module. The next module that ends in `/v2` becomes `deps-go-v2-2`, or takes the same name once the first
job is over, so LATELY cannot tell them apart either.

`slug` in `internal/kiln/job.go` names a job for the last part of what the check found, which for such a module is its
major version.

On the board, in the tab and in `kiln accept <job>`, the developer should be able to tell from its name what a job works
on.
