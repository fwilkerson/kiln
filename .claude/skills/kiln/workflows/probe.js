export const meta = {
  name: "probe",
  description:
    "Find what a spec has to settle before its build, by having agents plan it apart and comparing their plans",
  whenToUse: 'Before the developer approves a spec. Pass {"spec": "<path>"}.',
  phases: [
    { title: "Plan", detail: "two builders and a tester who cannot ask anyone" },
    { title: "Compare", detail: "where they differ, the spec is silent" },
  ],
};

if (!args?.spec)
  throw new Error('Pass the path of a spec, as in {"spec": ".kiln/specs/checkout.md"}');
const read = `Read the spec ${args.spec}, the project's README, and the code that the spec touches. Change no file.`;
const PLAN = {
  type: "object",
  required: ["builds", "choices", "false_claims"],
  properties: {
    builds: {
      type: "string",
      description: "what a user can do afterward, step by step, and what they see",
    },
    choices: {
      type: "array",
      description:
        "each point where the spec allowed more than one behavior that a user would notice",
      items: {
        type: "object",
        required: ["point", "chose"],
        properties: { point: { type: "string" }, chose: { type: "string" } },
      },
    },
    false_claims: {
      type: "array",
      description:
        "each thing the spec says of today that the code contradicts, with the file and line",
      items: { type: "string" },
    },
  },
};

const roles = [
  "You will build this spec alone. Plan it, and take the simplest reading of each sentence.",
  "You will build this spec alone. Plan it, and think first of who uses it and what goes wrong for them.",
  "Others will build this spec, and you will test what they built without seeing their change. Plan each check. Say how " +
    "each Goal could fail while every acceptance test passes.",
];
const plans = await parallel(
  roles.map(
    (role, i) => () =>
      agent(
        `${role} ${read} Nobody will answer a question, so decide each point that the spec leaves open, and record it.`,
        { label: ["simplest reading", "user first", "tester"][i], phase: "Plan", schema: PLAN },
      ),
  ),
);
const there = plans.filter(Boolean);
if (there.length < 2)
  throw new Error("Fewer than two plans came back, so there is nothing to compare. Run it again.");

phase("Compare");
const gaps = await agent(
  `${read} ${there.length} people planned its build, and could not talk to each other. Their plans are
below. Where two plans would give a user something different, or one had to guess, the spec is silent. Return the points
that the spec has to settle, since a wrong guess there

- would lose or expose something, or could not be taken back, or
- would build what the developer does not want, where nothing in the spec, the code or the README tells a builder so.

Leave out the rest, also where the plans differ. A builder gets most of them right alone, each line of a spec is one
more to follow, and a detail that anybody sees at once is cheap to change after. Check each false claim in the code, and
return those that would mislead a builder.\n\n${JSON.stringify(there, null, 1)}`,
  {
    label: "compare",
    schema: {
      type: "object",
      required: ["reads_as", "gaps"],
      properties: {
        reads_as: {
          type: "string",
          description: "what the spec builds, for someone who has not read it",
        },
        gaps: {
          type: "array",
          description: "the most harmful first",
          items: {
            type: "object",
            required: ["line", "silent_on", "readings", "if_wrong", "fix"],
            properties: {
              line: { type: "string", description: "the words of the spec that this is about" },
              silent_on: { type: "string" },
              readings: { type: "array", items: { type: "string" } },
              if_wrong: { type: "string", description: "what a wrong guess would cost, and whom" },
              fix: {
                type: "string",
                description: "words that would settle it, or the question for the developer",
              },
            },
          },
        },
      },
    },
  },
);
// @ts-expect-error: Claude Code runs this file as the body of a function
return gaps;
