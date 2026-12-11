import type { Run } from "../../api";

export type ChildRunGroupView = {
  parentID: string;
  children: Run[];
  running: boolean;
  truncated: boolean;
};

const isActive = (status: string) => ["pending", "queued", "running"].includes(status);

/**
 * Groups a parent's child runs into one compact list. Children are ordered
 * oldest first so the list reads like the conversation that spawned them.
 * `truncated` is set when the page size was reached and more may exist.
 */
export function groupChildRuns(parentID: string, children: Run[], limit = 50): ChildRunGroupView {
  const mine = children
    .filter((child) => child.ParentRunID === parentID)
    .sort((a, b) => (a.CreatedAt || 0) - (b.CreatedAt || 0) || a.ID.localeCompare(b.ID));
  return {
    parentID,
    children: mine,
    running: mine.some((child) => isActive(child.Status)),
    truncated: mine.length >= limit,
  };
}

/** Child runs that still need a refresh tick: the parent is running or any child is active. */
export function shouldRefreshChildRuns(parentStatus: string, children: Run[]): boolean {
  return isActive(parentStatus) || children.some((child) => isActive(child.Status));
}

export function childRunDuration(child: Run): number {
  if (!child.CreatedAt) return 0;
  const end = child.EndedAt || child.UpdatedAt || child.CreatedAt;
  return Math.max(0, end - child.CreatedAt);
}

/** A compact "agent · status · duration" line, using the app's existing status words. */
export type ChildRunRow = {
  id: string;
  agent: string;
  status: string;
  durationMs: number;
  prompt: string;
  error: string;
};

export function childRunRow(child: Run): ChildRunRow {
  return {
    id: child.ID,
    agent: child.AgentName?.trim() || "",
    status: child.Status,
    durationMs: childRunDuration(child),
    prompt: child.Prompt?.trim() || "",
    error: child.Error?.trim() || "",
  };
}

export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  const seconds = ms / 1000;
  if (seconds < 60) return `${seconds.toFixed(1)} s`;
  const minutes = Math.floor(seconds / 60);
  const rest = Math.round(seconds % 60);
  return `${minutes} m ${rest} s`;
}
