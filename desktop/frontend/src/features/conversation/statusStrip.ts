import type { Approval, Run } from "../../api";

export type StatusKind = "running" | "needs-you" | "queued" | "approvals" | "failed" | "cancelled" | "completed";
export type StatusTarget = "run" | "approval" | "last-reply";
export type StatusEntry = { kind: StatusKind; count?: number; error?: string };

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

export function deriveStatusEntries(input: { runs: Run[]; approvals: Approval[]; sessionID: string; questionCount?: number }): StatusEntry[] {
  if (!input.sessionID || input.sessionID === "home") return [];
  const current = latestActiveRun(input.runs, input.sessionID);
  const entries: StatusEntry[] = [];

  if (current) entries.push({ kind: current.Status === "running" ? ((input.questionCount ?? 0) > 0 ? "needs-you" : "running") : "queued" });
  const approvalCount = input.approvals.filter((approval) => approval.session === input.sessionID).length;
  if (approvalCount > 0) entries.push({ kind: "approvals", count: approvalCount });
  if (!current) {
    const last = latestRun(input.runs, input.sessionID);
    if (last?.Status === "failed") entries.push({ kind: "failed", error: last.Error || "" });
    else if (last?.Status === "cancelled") entries.push({ kind: "cancelled", error: last.Error || "" });
    else if (last?.Status === "completed") entries.push({ kind: "completed" });
  }
  return entries;
}

export function statusTarget(kind: StatusKind): StatusTarget {
  if (kind === "approvals" || kind === "needs-you") return "approval";
  if (kind === "completed") return "last-reply";
  return "run";
}

export function statusTone(entry: StatusEntry): string {
  switch (entry.kind) {
    case "running": return "busy";
    case "queued": return "queued";
    case "needs-you":
    case "approvals": return "waiting";
    case "failed": return "error";
    case "cancelled": return "stopped";
    default: return "done";
  }
}

