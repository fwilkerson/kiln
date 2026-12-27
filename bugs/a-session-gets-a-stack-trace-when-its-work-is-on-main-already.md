# A session gets a stack trace when its work is on main already

Seen on 2026-12-27 with kiln at be1bf35, with the real hook and with a test.

1. A session commits a fix.
2. The developer brings the same change to main themselves, and deletes the bug's report there.
3. The session ends its turn. kiln rebases the work, which leaves no commit, and then panics:

```text
panic: runtime error: index out of range [-1]
github.com/fwilkerson/kiln/internal/kiln.(*Repo).stop
	internal/kiln/hook.go:257
```

The hook exits with 2, so Claude Code hands the stack trace to the session as its next message, and again after each turn
that follows. LATELY never lists the job. No work is lost.

This test in `internal/board` shows it, with the helpers of `land_test.go`:

```go
func TestWorkThatMainHasAlready(t *testing.T) {
	s := fix(t)
	s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n"})
	s.change("chore: other", map[string]string{"other.go": "package cart\n"})
	s.git("cherry-pick", "kiln/"+s.job)
	s.git("rm", "--quiet", theBug)
	s.git("commit", "--quiet", "-m", "chore: gone")
	s.turn()
}
```

Such a job should be over like any other whose work is on main, and LATELY should list it. A build, whose spec is gone from
main in the same way, should end so too.
