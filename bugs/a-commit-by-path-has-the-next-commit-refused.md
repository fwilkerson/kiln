# After a commit by path that the hook repaired, the next commit is refused

Whoever commits a file by its path in this repository, as in `git commit -- <file>`, and whose file the hook repairs, is
left with the unrepaired text staged. The next commit then stops for that file, though nobody touched it since, and it
may have nothing to do with that commit.

## How I saw it

At 4d52066, in a scratch clone with the hooks of `lefthook.yml`:

1. I committed a tidy `internal/plain/zz.go`. Then I changed it, and left `func  Alpha()` with two spaces.
2. `git commit -m "feat: two" -- internal/plain/zz.go` succeeded. The commit and the working tree hold the repaired
   file. git's index still holds the one with two spaces, so `git status --short` says `MM internal/plain/zz.go`.
3. I added another file, tidy and new, and ran `git commit -m "feat: beta"`. The job `fix` refused it:

   ```text
   The commit needs a fix in files that also have changes which are not staged:
   internal/plain/zz.go
   Nothing has changed. Stage these files whole, or run this and stage your part again: mise run fix
   ```

For such a commit, git gives the hook an index of its own, and the `git add` at the end of the job `fix` reaches only
that one. With `git commit -a`, all is well. The hook from before 87eebb3 left the same text staged, and lefthook then
refused the next commit in words of its own.

## What should happen

After a commit by path that the hook repaired, nothing of that file is staged or changed, and the next commit goes
through. What else was staged stays staged as it was.
