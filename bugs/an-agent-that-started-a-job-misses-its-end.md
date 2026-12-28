# An agent that started a job misses its end where the work waits for the developer

An agent in another project started a job for the developer with `kiln build jig`, and never heard that it landed. The
developer had to tell it. Whoever coordinates work with kiln meets this for each job that waits for an accept, or asks
something.

## How it came about

- `kiln build` ends with "An agent that has to know runs kiln wait jig". The agent did so.
- `kiln wait` ended with 3 when the work was ready. The agent told the developer, who accepted it on the board. Nothing
  ran any more that could tell the agent of the landing. Another `kiln wait` would not have helped, since it returns at
  once for as long as the job needs the developer.
- The README has the answer, to have Claude Code's Monitor tool run `kiln events`. An agent in another project does not
  see that README. It sees `kiln help`, and what kiln prints.
- `kiln help` lists `kiln wait` and `kiln events`, and does not say which one suits whom. The agent had read both lines.
- `kiln wait --help` and `kiln accept --help` say `no job is named --help`, and `kiln events --help` says
  `flag: help requested`. So an agent that asks there learns nothing.

Seen with kiln at 15866c5.

## What should happen

- An agent that starts a job reads right there how to hear of all that becomes of it, until it is over. That includes
  what happens after the developer accepted or answered.
- Where `kiln wait` ends since the job needs the developer, it says that the job goes on after that, and how to hear of
  its end.
- `kiln help` tells which command is for one answer in a script, and which for following jobs.
- `--help` after any command shows help, and is never taken for a name.

These words are for agents that have no skill of kiln's loaded, so they stand in what kiln prints. A watch by Claude
Code's Monitor tool ends after 5 minutes unless it is given more, and after 30 at most. It then has to be started again.
`kiln events` begins with what ended in the last 10 minutes, so nothing is lost if that is soon.
