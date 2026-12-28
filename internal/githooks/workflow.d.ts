// What Claude Code gives a workflow, for the type check of plugin/workflows/. Claude Code publishes no types for it, so
// this follows its workflow-authoring skill. It lies outside plugin/, which ships to every project.
//
// A workflow ends in a return outside any function, which tsc takes for an error. The @ts-expect-error above it hides
// each other error of that line as well, so return a name alone, and build its value above.

interface AgentOptions {
  /** The name shown for the agent. */
  label?: string;
  /** The title of the phase that the agent is shown in. */
  phase?: string;
  /** The JSON Schema of the answer. Without it, the answer is text. */
  schema?: object;
  model?: string;
  effort?: "low" | "medium" | "high" | "xhigh" | "max";
  isolation?: "worktree";
  agentType?: string;
}

/** What the workflow was started with. Nothing checks its fields. */
declare const args: any;

declare const budget: { total: number | null; spent(): number; remaining(): number };

/** Starts an agent. Its answer is null where the agent was skipped or died. Nothing checks the answer's fields. */
declare function agent(prompt: string, options?: AgentOptions): Promise<any>;

declare function log(message: string): void;

/** Runs functions side by side, and waits for all. One that throws gives null. */
declare function parallel(run: (() => Promise<any>)[]): Promise<any[]>;

declare function phase(title: string): void;

/** Takes each item through the stages, without waiting for the other items. A stage that throws gives null. */
declare function pipeline<T>(
  items: readonly T[],
  ...stages: ((before: any, item: T, index: number) => any)[]
): Promise<any[]>;

declare function workflow(name: string | { scriptPath: string }, args?: any): Promise<any>;
