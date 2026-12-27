# A session whose work waits to be accepted prints its last message twice

As a session ends its turn and its work waits for the developer, its tab shows the final report as Claude Code renders it,
and right below it the same report again, in grey and with its Markdown as plain text:

```text
⎿ Stop says: kiln: the work passed, and lands with kiln accept mise. It changes what the developer decides: …

  With only mise installed, anyone can now clone kiln and run every check, …
```

The second one comes from kiln. `stop` in `internal/kiln/hook.go` puts the job's note into its reply, and for a job that is
`Ready` that note holds all that the session just said. A long report fills the screen twice, and the part that only kiln
knows is lost between the two.

The tab should show the report once. kiln should add only what the session did not say: that the work passed, why it
waits, and how it lands.

What the board shows of such a job is not part of this. The developer is settling that in a spec.
