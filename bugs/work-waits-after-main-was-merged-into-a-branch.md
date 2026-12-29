# Work waits for a report that its own fix took, once the developer merged main into a branch

A developer who merges main into a branch of theirs, and then fast-forwards main to that, is told that main no longer
holds the report of a job. But it was the job's own fix that deleted it.

1. A branch `theirs` starts from main while main holds `bugs/gone.md`.
2. The fix of that report lands, and deletes it.
3. The developer runs:

       git checkout theirs
       git commit --allow-empty -m "docs: say hello"
       git merge main
       git checkout main
       git merge --ff-only theirs

4. They ask the job's session for more, and it commits that and ends its turn.

The job is then ready and not landed, with the note: "Main no longer holds `bugs/gone.md`, which this work is for. Drop
the job, or accept the work as it is." Seen in a test of `internal/landing` that did these steps.

`Repo.Removal` in `internal/git/git.go` follows first parents alone. On main as it is then, the first parent of the
merge is the developer's branch, which still held the report. So the merge counts as what deleted it, and not the fix.

What the session adds should land by itself, as `TestMoreWorkLandsOnceTheReportWentWithTheJob` has it for other changes
to the history of main. Work should still wait where the developer withdrew the file in a merge, which
`TestRemovalInAMerge` in `internal/git` guards.
