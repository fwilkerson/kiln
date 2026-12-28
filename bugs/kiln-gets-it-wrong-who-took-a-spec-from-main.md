# kiln gets it wrong who took a spec or a report from main

Work waits for the developer where its spec or its report is gone from main and the job's own work did not take it. kiln
tells the two apart by one thing: whether the last commit on main that touched the file is in the job's `Commits`. See
`withdrawn` and `deletion` in `internal/kiln/guard.go`. That goes wrong both ways, each tried on 0ff4aa5.

## Work lands though the developer took its spec back

1. `kiln build checkout` commits the spec on main, and a session builds it.
2. The developer changes their mind, and undoes that commit with `git reset --hard HEAD~1`. kiln never pushes, so this
   is the plain way to do it.
3. The session ends its turn.

No commit on main tells of the spec any more, so kiln sees nothing wrong. The work lands with no word to the developer,
and brings the commit that they undid back to main. Where they delete the spec in a commit instead, the work waits.

## Work waits though the developer took nothing back

The board says "Main no longer holds `bugs/gone.md`, which this work is for. Drop the job, or accept the work as it is."
In each case below, kiln or the job's own work deleted the report. The developer then told the session to do more, and
what it added waits:

- The session had ended with `kiln done`, by which kiln deletes the report. The developer said "fix it anyway".
- A fix had landed, and the developer ran `git pull --rebase`, which gave kiln's commits on main new IDs.
- A fix had landed, and the developer merged an older branch with `--no-ff`, which still held the report. Here, `s` on
  the board fails too, since `Source` looks for the report in that merge's first parent.
- The developer merged the session's branch themselves, with `--no-ff`.

## What should happen

Work waits where main lost its spec or its report by anyone but kiln or the job, however they did that. Where kiln or
the job's own work took it, what the session adds lands by itself. `s` shows the file that the work is for in each case.
