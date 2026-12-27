export const meta = {
  name: "hunt",
  description:
    "Hunt for bugs in what changed lately, and return those that a second agent reproduced",
  whenToUse:
    'On a schedule, or before a release. Pass {"since": "<commit>"}, or {"focus": "<area>"} for any age of code.',
  phases: [
    { title: "Map", detail: "pick the code where a bug would hurt most" },
    { title: "Hunt", detail: "one hunter for each area" },
    { title: "Reproduce", detail: "see each bug happen, in a worktree of its own" },
  ],
};

const AREAS = 6;
const scope = args?.focus
  ? `the code of ${args.focus}`
  : `what \`git diff ${args?.since ?? "HEAD~20"}...HEAD\` changed`;

phase("Map");
const map = await agent(
  `Look at ${scope}. Pick at most ${AREAS} areas where a bug is likely and would hurt, the worst first. An area
is a few functions that work together, such as "how a retry charges a card". Skip docs and generated files.
Give the commit you looked at too.`,
  {
    label: "map",
    schema: {
      type: "object",
      required: ["commit", "areas", "left_out"],
      properties: {
        commit: {
          type: "string",
          pattern: "^[0-9a-f]{40,64}$",
          description: "what git rev-parse HEAD prints",
        },
        areas: {
          type: "array",
          items: {
            type: "object",
            required: ["name", "files", "risk"],
            properties: {
              name: { type: "string" },
              files: { type: "array", items: { type: "string" } },
              risk: { type: "string" },
            },
          },
        },
        left_out: { type: "string", description: "what changed and is in no area" },
      },
    },
  },
);
if (!map) throw new Error("The map did not come back, so nobody hunted. Run it again.");
if (map.left_out) log(`Not hunted: ${map.left_out}`);

const BUGS = {
  type: "object",
  required: ["bugs"],
  properties: {
    bugs: {
      type: "array",
      items: {
        type: "object",
        required: ["title", "file", "line", "when", "instead"],
        properties: {
          title: { type: "string" },
          file: { type: "string" },
          line: { type: "integer" },
          when: { type: "string", description: "the input or the order of events that shows it" },
          instead: { type: "string", description: "what should happen, and what says so" },
        },
      },
    },
  },
};
const PROOF = {
  type: "object",
  required: ["proofs"],
  properties: {
    proofs: {
      type: "array",
      items: {
        type: "object",
        required: ["number", "happens", "evidence"],
        properties: {
          number: { type: "integer" },
          happens: { type: "boolean" },
          evidence: {
            type: "string",
            description: "the test or the commands, and what they printed",
          },
        },
      },
    },
  },
};

/** @type {{ name: string; files: string[]; risk: string }[]} */
const areas = map.areas.slice(0, AREAS);
const hunted = await pipeline(
  areas,
  (a) =>
    agent(
      `Hunt for bugs in ${a.name}: ${a.files.join(", ")}. The risk: ${a.risk}. Leave out what \`bugs/\`
already reports. Change nothing. Report every bug you suspect, also one that you are unsure of: another agent tries to
make each happen.`,
      { label: a.name, phase: "Hunt", schema: BUGS },
    ),
  // Claude Code starts an agent's worktree from the remote's default branch, which lacks what was not pushed.
  (/** @type {{ bugs: any[] } | null} */ found, a) =>
    found?.bugs.length
      ? agent(
          `First run \`git reset --keep ${map.commit}\` in this worktree, which may start from an older commit.

Someone claims the bugs below in ${a.name}. For each, make it happen: write a test or run commands in this
worktree, which is yours to change. A bug that you cannot make happen does not count.\n\n` +
            found.bugs
              .map(
                (b, i) =>
                  `${i + 1}. ${b.file}:${b.line}: ${b.title}\n   When: ${b.when}\n   Should: ${b.instead}`,
              )
              .join("\n"),
          {
            label: `reproduce: ${a.name}`,
            phase: "Reproduce",
            schema: PROOF,
            isolation: "worktree",
          },
        ).then((/** @type {{ proofs: any[] } | null} */ p) =>
          found.bugs.flatMap((b, i) => {
            const proof = p?.proofs.find((x) => x.number === i + 1);
            return proof?.happens ? [{ ...b, evidence: proof.evidence }] : [];
          }),
        )
      : [],
);

const bugs = hunted.filter(Boolean).flat();
const lost = areas.filter((_, i) => !hunted[i]).map((a) => a.name);
if (lost.length) log(`The hunt broke off in: ${lost.join(", ")}`);
const result = { bugs, hunted: areas.map((a) => a.name), lost, left_out: map.left_out };
// @ts-expect-error: Claude Code runs this file as the body of a function
return result;
