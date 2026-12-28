# A message to a session at work answers a question that came up as it was written

The developer presses `m` on the board and writes to a session at work. If the session asks a question before they
press return, the message goes out as the answer to it. They may not have read the question, and nothing on the line
they write on says that there is one now. The session then acts on an answer that nobody gave.

The board holds back other input that was meant for what stood there before. A number key goes nowhere unless the text
on the screen is of the row as it is now (`stands` in `internal/board/board.go`), and `Press` in
`internal/claude/say.go` refuses it where the session asks something else by then. A permission takes no words, also
where it came up as the developer wrote (`TestAPermissionTakesNoWords`). A question is the case that is left out.

## How I saw it

At 4d52066, with this test in `internal/board`, and not yet in the real Claude Code:

```go
d := newDesk(t, atWork("alpha"))
d.read()
d.press("m")
d.press("also rename the flag")
d.look(kiln.TabNow{Block: "alpha", Name: "alpha", Live: rex.Status{State: rex.Blocked, Kind: rex.Question,
	Says: "answer: Delete the old orders?"}})
d.press("enter")
```

`*d.calls` then holds `say alpha also rename the flag`, though the board has not read the text of the question yet.
Before return, `d.refuses()` is `""`, and the foot reads only `to alpha ›` above the words. `claude.Say` takes words
for the answer wherever a session asks, as `TestSayLosesNoWords` has it in the case "a part".

## What should happen

Words that the developer began before a question came up do not answer it unseen. The board keeps them, and says that
the session asks something now. Two things stay: words written to a question that is on the screen answer it, and words
that follow a key on a question may go to its next part, as `TestWordsFollowTheKeyBeforeThem` has it.
