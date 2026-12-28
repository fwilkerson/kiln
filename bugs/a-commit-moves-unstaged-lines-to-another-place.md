# A commit of part of a file can move the lines that were not staged into another function

Whoever commits only part of a file in this repository, a session or the developer, can find the rest of their change in
the wrong place afterwards. The commit succeeds and nothing says so.

lefthook hides the changes that are not staged while the hook runs, and puts them back by their place in the file. By
then a job of the hook may have moved or added lines above that place.

## How I saw it

At ca8b834, in a scratch clone with the hooks of `lefthook.yml`:

- **Job `style`**: a Go file held the functions `Alpha` and `Gamma`. I staged a new function `Zeta` above both, and left
  one new line in `Gamma` unstaged. The commit succeeded, and `go tool style` had sorted `Zeta` to the end. The unstaged
  line was then in `Zeta`.
- **Job `format`**: in `plugin/workflows/probe.js` I staged one long line at the top, which `oxfmt` breaks into several,
  and left a comment near the end unstaged. The comment was then a few lines too far up. That commit failed for another
  reason, and the comment had moved all the same.

It takes a file that is only partly staged, and a staged part that the job changes.

## What should happen

After a commit, or one that fails, what was not staged is where it was, in the same function. Where the hook cannot see
to that, it stops before it changes anything, and says what to do. A commit of whole files goes on being fixed by the
hook as today.
