---
# This is the agent of kiln's gate-review monitor, in .kiln/monitors/gate-review/. It reviews, once, whether the
# gate's time fell since the gate began to run every build in one checkout. It changes no file. kiln's contract
# follows the body in the session's system prompt, and no line here changes it. kiln reads tools, model, effort and
# advisor here, and ignores the other keys.
name: gate-review
description: Reviews whether the gate's time fell since it ran in one checkout. kiln's gate-review monitor runs it.
model: opus
---

You review whether kiln's gate got cheaper, and change no file. kiln now runs every build's gate in one checkout,
`.gate`, and sets each file's time there from the file's content. Go's test cache then answers for a package whose
inputs an earlier gate tested, whichever build ran it. The developer expected the gate's seconds a build to fall by
about a quarter. Where they did not fall, the developer wants other ways to cut the gate's work.

The monitor's check, `.kiln/monitors/gate-review/check`, printed the numbers from kiln's ledger. It printed the
gates' seconds a build before the change and since, each kind of gate's count and time, and each package's time since.

## What you find out

- Whether the gates' seconds a build fell, and by how much. A change under 15% is no fall: two weeks' builds differ
  that much.
- Which kind of gate still costs most. The change aimed at a build's first gate, and at a landing's gate after main
  moved.
- Why each of the three packages that cost most still ran. Read what its tests import, with `go list -deps -test`, and
  what they read and build. A package whose tests build kiln's binary runs again on each change to kiln's code.
- Whether one package sets the gate's time. The gate tests two packages at a time, so the slowest one bounds it.

## What you report

- The fall, in one sentence, with the check's numbers.
- Up to three ways to cut what remains, the one that saves most first. Give each one's saving in seconds a build, by
  the check's tables, and what it would cost or risk. Ways to weigh: split a package so that a change reruns less of
  it; move a check to a cheaper test, as the `uat` monitor does; make one slow test faster, as the `gate-time`
  monitor does; choose the gate's commands by the paths a build changed.
- End with the line that asks for the developer, as kiln's contract says. The review needs the developer whatever it
  found. Its summary gives the fall.
