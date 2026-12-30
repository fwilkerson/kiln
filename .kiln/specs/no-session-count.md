# Stop asking each spec and task for a number of paid sessions

## Goals

- `/kiln:spec` and `/kiln:task` no longer have the writer say how many paid sessions a build may start to try things.
  A spec then speaks of trials only where the developer has a view on them, as with any other constraint.
- The reason: the line rests on one build whose trials cost about $45 where the developer had been told $4. That was a
  bad estimate, and no session that overstepped. The developer has seen limits do harm. One change to the coordinator's
  text has landed since without a try in a real session, because its spec allowed none.

## Acceptance tests

- Neither skill names a number or a limit of paid sessions, and no other text in `plugin/` does.
- All else that the two skills say is still there, and reads well where the sentences are gone.
- `.claude/skills/kiln/` holds what `plugin/` does.

## Constraints

- The developer decided to delete the line. Put nothing in its place, such as advice to estimate or to be sparing.
- 17814fb brought the line, with others that stay.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
