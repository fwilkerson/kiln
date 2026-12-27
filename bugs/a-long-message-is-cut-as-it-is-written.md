# A message written on the board is cut once it is longer than the line

On the board, `m` opens a line at the foot to write to a session. It is a single line (`textinput.New()` in
`internal/board/board.go`, drawn by `foot` in `internal/board/draw.go`), so a message that is wider than the pane scrolls
sideways, and its start is out of sight. The developer cannot read over what they are about to send. Their words: "an
overly long message cuts off because the chat area doesn't wrap".

They want to answer sessions from the board, without going to the tab. So they should see all of a message of a few
sentences as they write it, in a pane of any width that the board supports.
