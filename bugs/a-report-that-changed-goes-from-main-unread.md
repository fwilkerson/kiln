# A report that the developer changed goes from main, though its session never read the change

Seen on 2026-12-27 with kiln at 8b7cdf1, with a test.

1. A session fixes a bug, and its commit names the report.
2. The developer adds to that report on main, such as what else is broken.
3. The session ends its turn. The work lands, and kiln deletes the report with what the developer added.

Nothing files the rest of the bug any more, and nobody is told. It is left only in git's history.

This test in `internal/board` shows it, with the helpers of `land_test.go`:

```go
func TestAReportThatChanged(t *testing.T) {
	s := fix(t)
	s.commit("fix: x\n\nFixes: "+theBug, map[string]string{"cart.go": "package cart\n"})
	s.change("docs: more is broken", map[string]string{theBug: "# A page is lost\n\nAnd another one.\n"})
	s.turn()
	if !s.holds("main", theBug, "another one") {
		t.Error("the changed report went unread")
	}
}
```

kiln should delete no report that the session has not read as main holds it. It holds to that for the spec of a build.
