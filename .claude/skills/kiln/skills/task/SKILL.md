---
name: task
description: Starts work where what should change is settled and nothing is broken, such as a removal, a rename, a refactoring, an upgrade or docs, in a session of its own. Use it when the developer asks for such work and does not want it done here.
argument-hint: <what should change>
---

# Start a task

In a task, what should change is settled, and nothing is broken. Something broken is a bug, for `/kiln:bug`. If you
would have to guess what the developer wants to have, write and start nothing. Tell them what is open, and that
`/kiln:spec` settles it with them.

Write `.kiln/specs/<name>.md` in the main checkout, one page for someone who never saw this conversation:

- **Goals**: what is true afterwards, and why the developer wants that
- **Acceptance tests**: how anyone can tell that it is done, and that the rest works as before
- **Constraints**: what the developer decided, facts that the session could not find out, and what has to stay as it is.
  Say here too that the session asks before it changes anything else, and files what else it finds wrong with
  `/kiln:bug`. And say how many paid sessions it may start to try things, even if none, since without a number it may
  spend far more than the developer would.

The developer asked for this work, so start it without asking again, in the main checkout. This commits the page on
main:

```sh
kiln build <name>
```

Where it needs work of a job that has not landed yet, add `--after <job>`, and it starts by itself after that. Give it
again each time you run this until then, or the job starts at once.

Then tell them in a few lines what the page says. While the session is at work, the page can still change, and
`kiln build <name>` tells the session.
