# An open bug report is deleted when a commit only mentions it

Seen on 2026-12-27 with kiln at 171314b, with a test. As work lands, kiln deletes each report that its commits name as
fixed, as in `Fixes: bugs/last-page.md`. It takes more lines than that for one. Each of these in the message of a commit
that landed had `bugs/lost-page.md` deleted:

- `Fixes only the first half of bugs/lost-page.md`
- `fixes for bugs/lost-page.md are still to come.`, as the second line of a sentence
- `Fixes docs/bugs/lost-page.md`, which is another file

The bug is still there, its report is gone, and nobody hears of it. This shows it in `internal/board`, with the helpers
of `land_test.go`:

```go
s := build(t)
s.commit("feat: list carts\n\nFixes only the first half of "+theBug, map[string]string{"cart.go": "package cart\n"})
s.turn()
if !s.holds("main", theBug, "") {
	t.Error("an open report went from main")
}
```

A report should go only where a commit says that it fixes that file.
