# A session that landed once is closed a minute after it asks the developer something

Seen on 2026-12-27 with kiln at a7e0a01, with the test below.

Once a job's work has landed, its tab stays open for a minute, and the developer can give the session more to do. If the
session then ends its turn with a question, and has committed nothing yet, kiln says "the work is on main. This tab
closes in a minute." The tab closes with the question in it, and the job is over. Nothing on the board says that the
session asked something.

The same happens where the developer changes the spec within that minute and runs `kiln build` again. The session reads
the new spec, asks about it, and is closed. The approved spec stays on main, and no job builds it.

A session that asks with the AskUserQuestion tool does not end its turn, so that case is fine.

This test in `internal/board` shows it, with the helpers of `land_test.go`:

```go
func TestAQuestionAfterALandingWaits(t *testing.T) {
	s := build(t)
	s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n"})
	s.turn()
	s.hook(map[string]string{"hook_event_name": "UserPromptSubmit", "prompt": "Also wrap gifts."})
	s.hook(map[string]string{"hook_event_name": "Stop", "last_assistant_message": "Paper or ribbon?"})
	s.later()
	if err := s.repo.Settle(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !s.open() {
		t.Error("the tab closed on the session's question")
	}
}
```

A job whose session was given more to do since its work landed, and that ended its turn with nothing new to land, should
wait for the developer, as a job does that has landed nothing yet.
