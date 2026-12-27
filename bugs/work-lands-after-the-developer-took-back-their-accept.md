# Work lands after the developer took back an accept that main refused

Seen on 2026-12-27 with kiln at be1bf35, on the board and with a test.

1. Work on `billing/tax.go`, which `"ask"` names, waits. The developer has a change of their own to that file on main,
   not committed.
2. They press `a`. git refuses the merge, the board says that the work cannot land, and it waits on.
3. They undo their change, and tell the session: "wait, why 7? do not land this".
4. The session only answers. As its turn ends, the work lands.

This test in `internal/board` shows it, with the helpers of `land_test.go`:

```go
func TestWorkWaitsAfterARefusedAccept(t *testing.T) {
	s := build(t)
	s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7")})
	s.turn()
	s.look()
	write(t, s.repo.Top+"/billing/tax.go", tax("1"))
	s.accept()
	s.git("checkout", "--", "billing/tax.go")
	s.hook(map[string]string{"hook_event_name": "UserPromptSubmit", "prompt": "wait, why 7? do not land this"})
	s.turn()
	if s.holds("main", "billing/tax.go", "7") {
		t.Error("the work landed, though the developer said not to land it")
	}
}
```

After an accept that landed nothing, sensitive work should land only once the developer accepts again. The README says
so too: "commit or undo those changes, then `kiln accept <job>`". By the code, a board that is closed during an accept
may leave a job in the same state. That was not tried.
