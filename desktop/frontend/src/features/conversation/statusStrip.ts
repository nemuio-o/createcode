import type { Run } from "../../api";
import { waitingTotal, NOTHING_WAITING, type WaitingCounts } from "../app/waiting";

export type StatusKind = "running" | "needs-you" | "queued" | "failed" | "unknown" | "cancelled" | "completed";
export type StatusTarget = "run" | "decision" | "last-reply";
export type StatusEntry = { kind: StatusKind; waiting?: WaitingCounts; error?: string };

const ACTIVE = new Set(["running", "pending", "queued"]);

export function latestActiveRun(runs: Run[], sessionID: string): Run | undefined {
  return runs
    .filter((run) => run.SessionID === sessionID && ACTIVE.has(run.Status))
    .sort((left, right) => (right.UpdatedAt || 0) - (left.UpdatedAt || 0))[0];
}

export function latestRun(runs: Run[], sessionID: string): Run | undefined {
  return runs
    .filter((run) => run.SessionID === sessionID)
    .sort((left, right) => (right.UpdatedAt || 0) - (left.UpdatedAt || 0))[0];
}

export function deriveStatusEntries(input: { runs: Run[]; sessionID: string; waiting?: WaitingCounts }): StatusEntry[] {
  if (!input.sessionID || input.sessionID === "home") return [];
  const current = latestActiveRun(input.runs, input.sessionID);
  const entries: StatusEntry[] = [];

  // What waits for the user comes first and takes the place of "running": that run goes on only after the decision.
  const waiting = input.waiting ?? NOTHING_WAITING;
  const decide = waitingTotal(waiting) > 0;
  if (decide) entries.push({ kind: "needs-you", waiting });
  if (current?.Status === "running") { if (!decide) entries.push({ kind: "running" }); }
  else if (current) entries.push({ kind: "queued" });
  else {
    const last = latestRun(input.runs, input.sessionID);
    if (last?.Status === "failed") entries.push({ kind: "failed", error: last.Error || "" });
    else if (last?.Status === "interrupted_unknown") entries.push({ kind: "unknown", error: last.Error || "" });
    else if (last?.Status === "cancelled") entries.push({ kind: "cancelled", error: last.Error || "" });
    else if (last?.Status === "completed" && !decide) entries.push({ kind: "completed" });
  }
  return entries;
}

export function statusTarget(kind: StatusKind): StatusTarget {
  if (kind === "needs-you") return "decision";
  if (kind === "completed") return "last-reply";
  return "run";
}

export function statusTone(entry: StatusEntry): string {
  switch (entry.kind) {
    case "running": return "busy";
    case "queued": return "queued";
    case "needs-you": return "waiting";
    case "unknown": return "waiting";
    case "failed": return "error";
    case "cancelled": return "stopped";
    default: return "done";
  }
}

