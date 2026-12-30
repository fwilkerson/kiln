---
name: spec
description: Writes a spec with the developer, from a first draft to one they approve in .kiln/specs/, and starts its build. Use it when they want something built that still needs decisions of theirs, and are there to make them.
argument-hint: <spec name or idea>
---

# Write a spec

A spec says what the developer wants, how anyone can tell it works, and what the build must respect. The builder owns
the design and rarely asks, so the spec holds every answer that only the developer has.

## 1. Draft before you ask

If `.kiln/specs/<name>.md` exists, resume it. Otherwise copy [`template.md`](template.md) there, and fill in every
section, with your best guess wherever a question is open. A draft shows which questions are real.

Tell the developer in a few lines what the spec would build. Name each open question in one line, then ask the first.

## 2. Settle the open questions, one at a time

Ask only what the developer alone can answer: a goal, a matter of taste, a cost they bear, or a choice that is hard to
undo. Settle the rest yourself, and say what you decided. Ask first the question whose answer changes the most. Say what
each option would build, and what you recommend.

## 3. Write the acceptance tests

Each is something that a person could check by using the program. Together they cover every Goal, and the failures that
would hurt most, such as a payment declined or a message that arrives twice. A timeout, an exact message or a function's
name belongs in one only when the developer asked for it.

## 4. Write the constraints

A constraint is something the builder could get wrong, and could not learn from the code or by trying: a **decision**
with its reason, a **fact** about the outside world that it has no way to check, with its source, a **limit** on what
may change, or a **rule that is costly to undo**, for money, stored data, access or a contract between modules. If a
builder with a simpler design would be right to ignore a line, cut it.

Always say how many paid sessions the build may start to try things, even if none. The builder cannot know what the
developer would spend on that, and without a number it may spend far more.

## 5. Probe it

Once no question is open, run the workflow `kiln:probe` with `{"spec": ".kiln/specs/<name>.md"}`. Agents who never saw
this conversation each plan the build. It returns the points where a builder would have to guess, and a wrong guess
would cost something. Settle each in the spec, in few words, or ask the developer. It leaves out where the builder can
well decide alone, and so should the spec.

## 6. Get approval, and build it

Ask the developer to approve the spec. Beside the request, put each risk that the spec leaves open. Once they approve,
run this in the main checkout, which commits the spec on main and starts a session on it:

```sh
kiln build <name>
```

Where it needs work of a job that has not landed yet, add `--after <job>`, and it starts by itself after that. Give it
again each time you run this until then, or the job starts at once.

While the build is at work, the spec can still change: revise it here, and run `kiln build <name>` again once the
developer approves. The same session then builds what is new.

The spec goes from main once its work lands. Work that does not do what the spec said is a bug, for `/kiln:bug`. Another
wish is a new spec, for `/kiln:spec`.
