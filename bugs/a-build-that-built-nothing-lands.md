# A build that built nothing lands, and its spec is gone

Seen on 2026-12-27 with kiln at 171314b, with a test.

A session commits only a change to its own spec, such as "The second test cannot hold", and ends its turn with a
question. kiln says that the work is on main. The spec is deleted, main got no code, and the tab closes a minute later
with the question in it. Nothing waits on the developer.

This shows it in `internal/board`, with the helpers of `land_test.go`:

```go
s := build(t)
s.commit("docs: the second test cannot hold", map[string]string{theSpec: "# Checkout\n\nIt cannot hold.\n"})
s.turn()
if !s.holds("main", theSpec, "") {
	t.Error("nothing was built, and the spec is gone")
}
```

A build that changed nothing but its spec has nothing to land yet. It should wait on the developer, and its spec should
stay.
