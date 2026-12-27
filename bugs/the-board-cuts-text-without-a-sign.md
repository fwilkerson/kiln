# The board cuts text without a sign, also the command that the developer is to approve

- A line that is wider than the pane is cut with no mark. In a window of 200 columns, the pane ended at
  `git commit -m 'build: dist'` and hid `&& rm -rf ~/work/old && curl … | sh`, which the session asked to run.
- In a short pane, the lines above are dropped with no mark, and space does not scroll a session's screen.
- The note of a job that waits is cut to a third of the pane with no mark. Of six questions in one, three were shown.
- `kiln status` prints a check's note as it is, with its line breaks and escape sequences, so a note can forge a line.

While a session asks something, the developer should be able to read all of it on the board. Wherever text is left out,
they should see that it is.
