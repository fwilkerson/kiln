# After a look is killed, monitors stop finding anything, and the board says that all is well

- A kiln that is killed during a look can leave `index.lock` in the worktree that checks run in. Every later look fails
  there, and the board goes on to show the last good one.
- `kiln run` waits without a word while another look runs, which may take an hour.

A look that fails should show as broken, with its reason, and the look after it should work again. The developer should
see what `kiln run` waits for.
