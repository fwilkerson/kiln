# The first key after an accept does nothing but say that the job left the board

Seen by the developer on 2026-12-27, with the kiln of f5e8f4e, and read in the code at a608d96.

The developer accepts a job on the board. The job leaves, and the selection moves to the next row, such as a session.
They see that, and press return to go to that session. The board does not go there. It says at the foot, as an error,
that the job "left the board", and names the row that is selected. Only a second return goes there.

The board swallows that key so that one which was meant for the row that left does not reach the row in its place. That
helps where a row leaves by itself just as the developer presses a key. Here they sent the job away themselves. And
where a row left by itself long ago, the next key is lost as well.

A key should act on the row that the developer sees selected. Only one that they may have pressed before they could see
the change should do nothing.
