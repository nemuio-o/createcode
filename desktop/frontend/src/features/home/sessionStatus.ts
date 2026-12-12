import type { Approval, Notice, Run } from "../../api";

export type SessionStatus = "approval" | "error" | "running" | "queued" | "unread" | "idle";

export type SessionStatusInput = {
  runs: Run[];
  notices: Notice[];
  approvals: Approval[];
};

export type SessionStatusResult = {
  status: SessionStatus;
  approvalCount: number;
};

export type ShowFilter = "all" | "approval" | "error" | "running" | "unread";

const UNREAD_NOTICE = /^(completed|error|failed|cancelled|run[._]completed|task[._]completed)$/;
const FAILED_STATUS = new Set(["failed", "interrupted_unknown"]);
const RUNNING_STATUS = new Set(["running"]);
const QUEUED_STATUS = new Set(["pending", "queued"]);

function runTime(run: Run): number {
  return Number.isFinite(run.UpdatedAt) ? run.UpdatedAt : 0;
}

function latestRun(runs: Run[], sessionID: string): Run | undefined {
  let latest: Run | undefined;
  for (const run of runs) {
    if (run.SessionID !== sessionID) continue;
    if (!latest || runTime(run) >= runTime(latest)) latest = run;
  }
  return latest;
}

export function sessionStatus(sessionID: string, { runs, notices, approvals }: SessionStatusInput): SessionStatusResult {
  const approvalCount = approvals.filter((approval) => approval.session === sessionID && approval.status === "pending").length;
  if (approvalCount > 0) return { status: "approval", approvalCount };

  const latest = latestRun(runs, sessionID);
  if (latest && FAILED_STATUS.has(latest.Status)) return { status: "error", approvalCount };
  if (latest && RUNNING_STATUS.has(latest.Status)) return { status: "running", approvalCount };
  if (latest && QUEUED_STATUS.has(latest.Status)) return { status: "queued", approvalCount };

  const unread = notices.some((notice) => notice.session === sessionID && !notice.read_at && UNREAD_NOTICE.test(notice.type));
  if (unread) return { status: "unread", approvalCount };

  return { status: "idle", approvalCount };
}

export function matchesShow(status: SessionStatus, filter: ShowFilter): boolean {
  if (filter === "all") return true;
  if (filter === "running") return status === "running" || status === "queued";
  return status === filter;
}

export type Translate = (english: string, japanese: string) => string;

export function sessionStatusLabel(status: SessionStatus, approvalCount: number, t: Translate): string {
  switch (status) {
    case "approval": return t(`Waiting for your approval (${approvalCount})`, `承認待ち（${approvalCount} 件）`);
    case "error": return t("Last run failed", "前回の実行が失敗");
    case "running": return t("Running", "実行中");
    case "queued": return t("Queued", "待機中");
    case "unread": return t("Finished with an unread update", "完了・未読の更新があります");
    default: return t("Idle", "停止中");
  }
}

export function sessionStatusTabTitle(title: string, result: SessionStatusResult | null | undefined, t: Translate): string {
  if (!result || result.status === "idle") return title;
  return `${title} — ${sessionStatusLabel(result.status, result.approvalCount, t)}`;
}
