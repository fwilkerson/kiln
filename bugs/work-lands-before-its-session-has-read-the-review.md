# Work can land before its session has read what the review found

Claude Code runs `/code-review` in an agent in the background. The `Skill` tool returns at once, and kiln takes the hook
`PostToolUse` of that moment for the sign that the review ran. While the agent works, the hook `Stop` names it in
`background_tasks`, and kiln waits. Where the agent ended, and the session has not heard from it yet, that list is
empty, and kiln judges the work.

Seen on 2026-12-27 at 06d824f, with Claude Code 2.1.358, by having `Repo.Hook` note each event while `mise run journeys`
ran. In each of 14 runs, the build of `tax` ended two turns, the first before it heard of the review. The events of one
session, with their seconds:

```text
53.510 PreToolUse
53.662 PostToolUse
53.725 Stop              background_tasks=[]
53.979 UserPromptSubmit  <task-notification>
54.019 Stop              background_tasks=[]
```

By the code, work that waits for nobody lands at the first `Stop`, whatever the review found. The script of the journeys
has its review answer at once. In a real build, this takes a review that ends just before the session's turn does, and
nobody has seen that yet.

It also is the likely cause of a journey that fails now and then: "work on a file that `"ask"` names waits, and one
accept on the board lands it", in 4 of 20 runs at 574037f. The job becomes ready at the first `Stop` and again at the
second. In two of those runs, an accept in between was refused:

```text
nothing was done, since tax changed, and is ready by now: look again
```

Work should be judged only once its session has heard what the review found. That journey should then pass each time.
