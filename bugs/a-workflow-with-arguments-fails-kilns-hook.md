# kiln's hook fails each time a session starts a workflow with arguments

Whoever has a workflow run in a session of kiln, a coordinator or a job, sees this after it:

> PostToolUse:Workflow hook failed
> kiln: the hook's event: json: cannot unmarshal object into Go struct field hookEvent.tool_input.args of type string

kiln does not hear of that workflow at all, since `Hear` returns before it reads the rest.

## How it was seen

In the project odh, on 2026-12-30 at 10:30, its coordinator ran the workflow `kiln:probe` with
`{"spec": ".kiln/specs/allergens.md"}`. The developer says that they have seen the message often. The skills
`kiln:spec`, `kiln:hunt` and `kiln:design` all have a session pass such an object, so each of their runs meets it.

`hookEvent` in `internal/claude/event.go` reads `tool_input.args` as a string. That is right for the tool Skill. The
tool Workflow takes any value there, and `plugin/hooks/hooks.json` sends its events to the same hook.

Read in the code, and not seen: the event would have given kiln the workflow's `taskId`. So where a review of a job runs
as such a workflow, kiln may not count it as begun.

## What should happen

- kiln hears of each workflow that a session starts, whatever its arguments are.
- A part of an event that kiln does not need cannot keep it from the rest.
