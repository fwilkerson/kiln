# The next coordinator reads the developer's answer beside words that it does not answer

kiln keeps what the developer types to a coordinator, each with what it answers, and hands both over for the notes. For
typed words, that is the last paragraph of the last reply, whatever it says. Once anything came between a question and
its answer, the answer stands beside something else. A new coordinator, or one after a compaction, has no other way to
learn what "yes, the second one" was about, so a decision is lost or noted wrong.

A coordinator asks each question once, and says little on what lands. So the question is seldom in its last reply.

## How it was seen

In a scratch project, on 2026-12-30, a coordinator had asked three questions, and then three jobs landed. The reply to
the last of them ended without a question. `.git/kiln/book.json` then held, for what the developer typed next:

```json
"before": "Nothing is being built now. The log results and the three open questions are in my message from last night.",
"text": "I'm back. What is open? And how many lines has logs/day01.log?"
```

After a landing that needed no message, Claude Code's transcript holds "No response requested." as the reply. An answer
typed then would likely stand beside that. This was not tried.

`Coordinator.Replied` in `internal/coordinator/coordinator.go` keeps the last paragraph of each reply, over the one
before.

## What should happen

Whoever writes the notes can tell from what kiln hands over which question the developer answered, also where jobs
landed or agents returned since it was asked.
