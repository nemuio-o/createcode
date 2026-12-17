import type { Approval, Run } from "../../api";

/** How long the summary stays when nobody is reading it. */
export const AWAY_SHOW_MS = 10_000;

export const AWAY_THRESHOLD_MS = 10 * 60 * 1000;

const FAILED_STATUSES = new Set(["failed", "interrupted_unknown"]);
const COMPLETED_STATUSES = new Set(["completed"]);

export type AwayRun = {
  id: string;
  session: string;
  title: string;
  status: string;
  at: number;
};

export type AwayApproval = {
  id: string;
  session: string;
  tool: string;
  at: number;
};

export type AwaySummaryData = {
  completed: AwayRun[];
  failed: AwayRun[];
  approvals: AwayApproval[];
  total: number;
};

export const isFailedStatus = (status: string) => FAILED_STATUSES.has(status);
export const isCompletedStatus = (status: string) => COMPLETED_STATUSES.has(status);
export const isTerminalStatus = (status: string) => isFailedStatus(status) || isCompletedStatus(status);

export function runEndedAt(run: Run): number {
  return run.EndedAt ?? run.UpdatedAt ?? run.CreatedAt ?? 0;
}

export function awayDue(now: number, lastActive: number, threshold = AWAY_THRESHOLD_MS): boolean {
  return Number.isFinite(lastActive) && now - lastActive >= threshold;
}

const firstLine = (text: string, limit = 90) => {
  const line = (text || "").trim().split(/\r?\n/)[0] || "";
  return line.length > limit ? `${line.slice(0, limit - 1)}…` : line;
};

export function collectAway({
  since,
  runs,
  approvals,
  titleOf,
}: {
  since: number;
  runs: Run[];
  approvals: Approval[];
  titleOf?: (sessionId: string) => string;
}): AwaySummaryData {
  const byId = new Map<string, Run>();
  for (const run of runs) {
    if (!run || !run.ID) continue;
    const existing = byId.get(run.ID);
    if (!existing || runEndedAt(run) > runEndedAt(existing)) byId.set(run.ID, run);
  }
  const finished: AwayRun[] = [];
  for (const run of byId.values()) {
    if (!isTerminalStatus(run.Status)) continue;
    const at = runEndedAt(run);
    if (at <= since) continue;
    finished.push({
      id: run.ID,
      session: run.SessionID,
      title: firstLine(run.Prompt) || titleOf?.(run.SessionID) || "",
      status: run.Status,
      at,
    });
  }
  finished.sort((left, right) => right.at - left.at);
  const seenApprovals = new Set<string>();
  const waiting: AwayApproval[] = [];
  for (const approval of approvals) {
    if (!approval || !approval.id || seenApprovals.has(approval.id)) continue;
    if (approval.status && approval.status !== "pending") continue;
    seenApprovals.add(approval.id);
    waiting.push({
      id: approval.id,
      session: approval.session,
      tool: approval.tool,
      at: approval.requested_at || 0,
    });
  }
  waiting.sort((left, right) => right.at - left.at);
  const completed = finished.filter((run) => isCompletedStatus(run.status));
  const failed = finished.filter((run) => isFailedStatus(run.status));
  return {
    completed,
    failed,
    approvals: waiting,
    total: completed.length + failed.length + waiting.length,
  };
}

