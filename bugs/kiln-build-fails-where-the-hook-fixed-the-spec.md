# `kiln build` fails where the project's commit hook fixed the spec

`kiln build <spec>` commits the spec first. Many commit hooks fix a file, such as lines that are too long, and then
refuse that commit so that the fix can be looked at. jig's hook does, and so do most hooks of pre-commit. `kiln build`
then fails, though all it needs is to be run once more. An agent that starts a job gets an error, and advice that does
not fit what it ran.

## How it came about

In a project with jig's hook, two lines of a new spec were too long. `kiln build test-cache` failed with:

```text
jig fixed .kiln/specs/test-cache.md. Run the same git commit again.
```

The agent had run no `git commit`. It ran `kiln build test-cache` again, and that went through. `approve` in
`internal/kiln/job.go` makes this commit. I did not reproduce it in kiln's own repository, whose hook fixes no spec.

## What should happen

Where the hook only fixed the spec, `kiln build` starts the job on the first try, with the spec as the hook left it.
Where the hook refuses the spec for another reason, `kiln build` fails as today, with the hook's words, and does not try
for ever.
