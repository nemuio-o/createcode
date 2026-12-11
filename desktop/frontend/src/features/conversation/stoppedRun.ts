import type { Approval, RunIntent } from "../../api";
import type { PlanStep } from "./planEvents";

// What a stopped run finished and what it left (roadmap S3). Built only from
// what the server already records: the plan steps, the run's tool operations
// and the approvals that expired while it waited. The server is not changed.

/** Run states where the person stopped it or it ended early. */
const STOPPED = new Set(["cancelled", "failed", "interrupted", "interrupted_unknown"]);

export function isStoppedStatus(status: string): boolean {
  return STOPPED.has(status);
}

export type ToolCount = { tool: string; count: number };

export type StoppedRunSummary = {
  doneSteps: string[];
  leftSteps: string[];
  /** Tool operations that finished without an error. */
  doneTools: ToolCount[];
  /** Tool operations that ended in an error. */
  failedTools: ToolCount[];
  /** Tool operations with no recorded outcome: they may or may not have run. */
  unknownTools: ToolCount[];
  /** Tools that never ran because their approval expired. */
  expiredApprovals: ToolCount[];
};

function countByTool(names: string[]): ToolCount[] {
  const counts = new Map<string, number>();
  for (const name of names) counts.set(name, (counts.get(name) ?? 0) + 1);
  return [...counts].map(([tool, count]) => ({ tool, count }));
}

export function summarizeStoppedRun(runID: string, steps: PlanStep[], intents: RunIntent[], approvals: Approval[]): StoppedRunSummary {
  const own = intents.filter((intent) => !intent.run_id || intent.run_id === runID);
  const outcome = (intent: RunIntent) => intent.outcome.trim().toLowerCase();
  return {
    doneSteps: steps.filter((step) => step.status === "completed").map((step) => step.step),
    leftSteps: steps.filter((step) => step.status !== "completed").map((step) => step.step),
    doneTools: countByTool(own.filter((intent) => outcome(intent) === "success").map((intent) => intent.tool)),
    failedTools: countByTool(own.filter((intent) => outcome(intent) === "error").map((intent) => intent.tool)),
    unknownTools: countByTool(own.filter((intent) => !["success", "error"].includes(outcome(intent))).map((intent) => intent.tool)),
    expiredApprovals: countByTool(approvals.filter((approval) => approval.run_id === runID && approval.status === "expired").map((approval) => approval.tool)),
  };
}

export function doneCount(summary: StoppedRunSummary): number {
  return summary.doneSteps.length + summary.doneTools.reduce((sum, item) => sum + item.count, 0);
}

export function leftCount(summary: StoppedRunSummary): number {
  const tools = [...summary.failedTools, ...summary.unknownTools, ...summary.expiredApprovals];
  return summary.leftSteps.length + tools.reduce((sum, item) => sum + item.count, 0);
}

export function isEmptySummary(summary: StoppedRunSummary): boolean {
  return doneCount(summary) === 0 && leftCount(summary) === 0;
}
