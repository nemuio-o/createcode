import type { Run } from "../../api";
import { waitingEntries, type WaitingEntry, type WaitingSources } from "./waiting";

/** How long the summary stays when nobody is reading it. */
export const AWAY_SHOW_MS = 10_000;

export const AWAY_THRESHOLD_MS = 10 * 60 * 1000;

const COMPLETED_STATUSES = new Set(["completed"]);

export type AwayRun = {
  id: string;
  session: string;
  title: string;
  status: string;
  at: number;
};

export type AwaySummaryData = {
  completed: AwayRun[];
  failed: AwayRun[];
  /** Stopped before the result was saved. */
  unclear: AwayRun[];
  waiting: WaitingEntry[];
  total: number;
};

export const isFailedStatus = (status: string) => status === "failed";
export const isUnclearStatus = (status: string) => status === "interrupted_unknown";
export const isCompletedStatus = (status: string) => COMPLETED_STATUSES.has(status);
export const isTerminalStatus = (status: string) => isFailedStatus(status) || isUnclearStatus(status) || isCompletedStatus(status);

/** The decision came with this run or after it. An older one of the same thread says nothing about the run. */
export const waitsSinceRun = (run: Run, item: WaitingEntry) => item.session === run.SessionID && item.at >= (run.CreatedAt ?? run.UpdatedAt ?? 0);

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
  titleOf,
  ...sources
}: {
  since: number;
  runs: Run[];
  titleOf?: (sessionId: string) => string;
} & WaitingSources): AwaySummaryData {
  const byId = new Map<string, Run>();
  for (const run of runs) {
    if (!run || !run.ID) continue;
    const existing = byId.get(run.ID);
    if (!existing || runEndedAt(run) > runEndedAt(existing)) byId.set(run.ID, run);
  }
  const finished: AwayRun[] = [];
  const waiting = waitingEntries(sources);
  for (const run of byId.values()) {
    if (!isTerminalStatus(run.Status)) continue;
    const at = runEndedAt(run);
    if (at <= since) continue;
    // Its run ended, but the thread waits for a decision: it is listed there, not as done.
    if (isCompletedStatus(run.Status) && waiting.some((item) => waitsSinceRun(run, item))) continue;
    finished.push({
      id: run.ID,
      session: run.SessionID,
      title: firstLine(run.Prompt) || titleOf?.(run.SessionID) || "",
      status: run.Status,
      at,
    });
  }
  finished.sort((left, right) => right.at - left.at);
  const completed = finished.filter((run) => isCompletedStatus(run.status));
  const failed = finished.filter((run) => isFailedStatus(run.status));
  const unclear = finished.filter((run) => isUnclearStatus(run.status));
  return {
    completed,
    failed,
    unclear,
    waiting,
    // A decision that already waited before is listed, but is no reason to show the summary.
    total: completed.length + failed.length + unclear.length + waiting.filter((item) => item.at > since).length,
  };
}

