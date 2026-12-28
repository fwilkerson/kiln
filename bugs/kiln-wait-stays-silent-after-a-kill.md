# An agent that runs `kiln wait` hears nothing more once the kiln that lands the work is killed

`kiln wait <job>` and `kiln events` stay silent for good where all of this holds:

- no monitor is on, so launchd runs no `kiln tick`
- no board is open, and no `kiln accept` waits
- the `kiln land` of the job was killed, either in the middle of the landing or before it told the session why the work
  was refused

Only a look takes over from a killed kiln: `Repo.Settle`, by the board and `kiln tick`, or the loop of `Repo.Accept`.
`Repo.Wait` and `Repo.Events` only read the jobs. They report nothing either, since `Facts.Needs` in
`internal/job/facts.go` is "" for a job that is landing, or that has an `Unsaid`, though its session stopped. It counts
on kiln to go on.

The review of the spec cut-off found this by reading the code. Nobody has run it yet. For a landing it was so before
that spec, and the spec added the case of the session that has yet to hear.

Whoever waits for a job should hear how it ends, or that it needs someone, also after a kill.
