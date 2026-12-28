---
paths:
  - "plugin/**/*.{md,js}"
  - "internal/kiln/monitors/*.md"
  - ".kiln/monitors/*.md"
  - "/CLAUDE.md"
---

# What we know about writing for agents

For whoever changes what an agent reads. Claude Code loads it only for the files above.

Each entry says what to do, and what that rests on:

- **Tried**: we compared builds or fixes. Our trials are small, mostly one run for each version, on Claude Opus 5.6.
- **Published**: someone else measured it, or Anthropic advises it.
- **Judgment**: nobody measured it.

## What to do

**Say what is wanted and why, and leave the how open.** An agent builds the how as written, faults included.
*Tried:* two bug reports that named a remedy got just that remedy, and one of them brought a new bug. Builds from specs
without a design section met every acceptance test, at 41% of the cost of builds with one, though those had other steps
too.

**Give the decisions that no agent can guess.** Goals and acceptance tests are such decisions.
*Tried:* on four features, builds from a short intent missed 9 approved behaviors, and builds from a spec missed none.

**Settle what a wrong guess would cost, and leave the rest to the builder.** *Tried:* of 17 points that one spec left
open, a build got 11 right alone. Of the 6 others, two would have done harm, and four were details. Another spec gave as
good a build without its Constraints, but for part of one decision.

**Tell whoever looks for problems what one has to be worth.**
*Tried:* our hunter filed 59 reports, and 16 for the same finds once its text said what earns one.

**Have a reviewer try each proposal before it gives it.** *Tried:* told so, `/legible` went from 18 wrong proposals of
282 to none of 253.

**Run a review of code at effort xhigh.** *Tried:* at medium, the same `/legible` got 8 of 195 wrong, and found a
quarter less.

**Cut what the agent does or knows unasked.** Length is not the measure: we have not shown that shorter is better.
*Tried:* general Go guidance made no difference that we could measure. *Published:* Anthropic asks of each paragraph
whether it [justifies its tokens][skills].

**Name an action when you need one done or left out.**
*Tried:* with "Run no test", audits that ran tests went from 3 of 3 to 0 of 3.

**Give the reason with the rule.** *Published:* Claude [generalizes from the explanation][general].

**Put what must hold in code.** *Published:* a prompt [isn't a guarantee][opus]. *Tried:* three builds raised a
project's limit to get past its gate.

**Ask for proof in the real program, and for few lasting tests.**
*Tried:* 255 runs of lasting acceptance tests caught no accident, while the median gate went from 12 to 403 seconds.
*Published:* in an app that agents built, people who ran it found [44 of 95 defects][defects], and tests 6.

**Give a builder or a judge under trial a session of its own.** A subagent gets its caller's effort and the developer's
messages. *Tried:* one of our judges had read what the developer hoped for.

## What we do not know

- Whether the probe lowers the number of bugs. In our one trial it did not.
- Which effort suits a build. All of ours ran at medium.

## Models

Read the page of the model that the sessions run on, and change a text only for a behavior you saw. Claude Code has its
own prompts for the rest.

- Claude Opus 5.6: [Anthropic's page][opus]. We have seen nothing yet that needs a text of ours.

When the sessions move to another model, change its line here, and try the entries marked *Tried* again before you rely
on them.

## Keep this short

- Leave out an entry that changes nothing in what someone writes.
- The numbers behind an entry go in the message of the commit that brings it.
- Delete an entry when a trial contradicts it, or once code holds it.
- Link to Anthropic's pages, and copy nothing from them.
- Past 700 words, something leaves before anything comes in.

[defects]: https://arxiv.org/pdf/2612.04234
[general]: https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/claude-prompting-best-practices
[opus]: https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/prompting-claude-opus-5-6
[skills]: https://platform.claude.com/docs/en/agents-and-tools/agent-skills/best-practices
