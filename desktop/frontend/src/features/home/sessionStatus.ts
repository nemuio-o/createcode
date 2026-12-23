import type { Approval, Notice, PendingQuestion, Run, WaitingPlan } from "../../api";
import { stateWordLabel } from "../conversation/stateWords";
import { waitingIn, waitingLabel, waitingTotal, NOTHING_WAITING, type WaitingCounts } from "../app/waiting";

export type SessionStatus = "waiting" | "error" | "unknown" | "running" | "queued" | "unread" | "idle";

export type SessionStatusInput = {
  runs: Run[];
  notices: Notice[];
  approvals: Approval[];
  questions?: PendingQuestion[];
  plans?: WaitingPlan[];
};

export type SessionStatusResult = {
  status: SessionStatus;
  waiting: WaitingCounts;
};


const UNREAD_NOTICE = /^(completed|error|failed|cancelled|run[._]completed|task[._]completed)$/;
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

export function sessionStatus(sessionID: string, { runs, notices, ...sources }: SessionStatusInput): SessionStatusResult {
  const waiting = waitingIn(sessionID, sources);
  if (waitingTotal(waiting) > 0) return { status: "waiting", waiting };

  const latest = latestRun(runs, sessionID);
  if (latest?.Status === "failed") return { status: "error", waiting };
  if (latest?.Status === "interrupted_unknown") return { status: "unknown", waiting };
  if (latest && RUNNING_STATUS.has(latest.Status)) return { status: "running", waiting };
  if (latest && QUEUED_STATUS.has(latest.Status)) return { status: "queued", waiting };

  const unread = notices.some((notice) => notice.session === sessionID && !notice.read_at && UNREAD_NOTICE.test(notice.type));
  if (unread) return { status: "unread", waiting };

  return { status: "idle", waiting };
}

export type Translate = (english: string, japanese: string) => string;

export function sessionStatusLabel(status: SessionStatus, waiting: WaitingCounts | undefined, t: Translate): string {
  switch (status) {
    case "waiting": return waitingLabel(waiting ?? NOTHING_WAITING, t);
    case "error": return t("Last run failed", "前回の実行が失敗");
    case "running": return stateWordLabel("running", t);
    case "unknown": return t("Outcome of the last run is unknown", "前回の実行は結果が分からない");
    case "queued": return stateWordLabel("waiting", t);
    case "unread": return t("Finished with an unread update", "完了・未読の更新があります");
    default: return t("Not running", "実行していません");
  }
}

export function sessionStatusTabTitle(title: string, result: SessionStatusResult | null | undefined, t: Translate): string {
  if (!result || result.status === "idle") return title;
  return `${title} — ${sessionStatusLabel(result.status, result.waiting, t)}`;
}
