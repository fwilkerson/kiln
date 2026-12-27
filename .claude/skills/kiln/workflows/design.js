export const meta = {
  name: "design",
  description:
    "Settle a design that is hard to undo: three agents each build it from another start, and two judges pick",
  whenToUse:
    'Only when the developer asks, or a spec does, since it costs about five sessions. Pass {"task": "<what to build>", "from": "<commit to build on, from git rev-parse HEAD>"}.',
  phases: [
    { title: "Build", detail: "three designs, each in a worktree of its own" },
    { title: "Judge", detail: "two judges, who each see the designs in another order" },
  ],
};

if (!args?.task) throw new Error('Say what to design, as in {"task": "the API that plugins call"}');
// Claude Code starts an agent's worktree from the remote's default branch, which lacks what was not pushed. There, a
// name such as HEAD would mean another commit.
if (!/^[0-9a-f]{7,64}$/.test(args.from ?? ""))
  throw new Error('Pass the commit to build on as "from", from git rev-parse HEAD');
/** @type {string[]} */
const starts = args.starts ?? [
  "the smallest thing that could work. Add a part only once a use needs it",
  "the caller. Write the code that will use it first, for its three most common uses, and then what makes that code work",
  "what goes wrong. List how it can be misused or fail, and find the shape where most of those cannot be written",
];
const DESIGN = {
  type: "object",
  required: ["commit", "summary", "weakest"],
  properties: {
    commit: {
      type: "string",
      description: "the commit that holds your work, from git rev-parse HEAD",
    },
    summary: { type: "string", description: "the design, and why it is so" },
    weakest: { type: "string", description: "where it is weakest" },
  },
};
const designs = (
  await parallel(
    starts.map(
      (start, i) => () =>
        agent(
          `First run \`git reset --keep ${args.from}\` in this worktree, which may start from an older commit.

Design and build this: ${args.task}\n\nStart from ${start}. Build enough to show that it works: the real interface,
its hardest part, and a test for each of its main uses. Commit your work in this worktree.`,
          { label: `design ${i + 1}`, phase: "Build", schema: DESIGN, isolation: "worktree" },
        ),
    ),
  )
)
  .map((d, i) => d && { ...d, name: `design ${i + 1}` })
  .filter(Boolean);
if (designs.length < 2)
  throw new Error("Fewer than two designs came back, so there is nothing to judge.");

phase("Judge");
/** @param {any[]} list */
const show = (list) =>
  list
    .map(
      (d) =>
        `## ${d.name}, commit ${d.commit}\n${d.summary}\nIts author calls this its weakest point: ${d.weakest}`,
    )
    .join("\n\n");
const verdicts = await parallel(
  [designs, designs.toReversed()].map(
    (list, i) => () =>
      agent(
        `Pick the best of these designs for: ${args.task}\n\nRead each with \`git show\` and \`git diff ${args.from}...<commit>\`. For each,
write the next likely change to it, and a caller who gets it wrong. Go by what the code shows, not by how it is
described. Change nothing.\n\n${show(list)}`,
        {
          label: `judge ${i + 1}`,
          phase: "Judge",
          schema: {
            type: "object",
            required: ["pick", "why", "take_from_others"],
            properties: {
              pick: { type: "string", enum: designs.map((d) => d.name) },
              why: { type: "string" },
              take_from_others: { type: "array", items: { type: "string" } },
            },
          },
        },
      ),
  ),
);
const votes = verdicts.filter(Boolean);
const agreed = votes.length === 2 && votes[0].pick === votes[1].pick;
const result = { agreed, verdicts: votes, designs };
// @ts-expect-error: Claude Code runs this file as the body of a function
return result;
