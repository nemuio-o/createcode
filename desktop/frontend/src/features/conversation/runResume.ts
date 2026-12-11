import { useEffect, useState } from "react";
import type { Run, RunDetail, RunResume, RunRetry } from "../../api";

type T = (english: string, japanese: string) => string;

/** What the run's footer offers for picking a stopped goal run back up (roadmap C3). */
export type ResumeOffer =
  | { kind: "button" }
  | { kind: "blocked"; reason: string }
  | { kind: "resumed"; runID: string };

/** Reasons that say why this goal run cannot go on right now. The others mean resuming does not apply to it. */
const BLOCKING = new Set(["open_intents", "session_busy", "workspace_missing", "stopped", "active"]);

/** Older servers do not report `resume`; guess from the run the way the screen always did. */
function looksResumable(run: Run): boolean {
  return run.Status === "failed" && run.StopReason === "max-turns" && !!run.Goal?.trim() && !!run.DoneCmd?.trim();
}

/** `resume` is undefined while it is being read, and null when the server did not report it. */
export function resumeOffer(run: Run, resume: RunResume | null | undefined): ResumeOffer | null {
  if (resume === undefined) return null;
  if (resume === null) return looksResumable(run) ? { kind: "button" } : null;
  if (resume.eligible) return { kind: "button" };
  if (resume.reason === "already_resumed" && resume.resumed_run_id) return { kind: "resumed", runID: resume.resumed_run_id };
  if (resume.reason && BLOCKING.has(resume.reason)) return { kind: "blocked", reason: resume.reason };
  return null;
}

export function resumeReasonText(reason: string, t: T): string {
  switch (reason) {
    case "open_intents": return t("Can't resume yet: a tool's outcome is still unknown. Check it first.", "まだ再開できません。結果の分からないツールがあります。先に確かめてください。");
    case "session_busy": return t("Can't resume while another run in this conversation is queued or running.", "この会話で別の実行が待機中か実行中のため、再開できません。");
    case "workspace_missing": return t("Can't resume: the project folder is gone.", "プロジェクトのフォルダーが見つからないため、再開できません。");
    case "stopped": return t("Can't resume: the run was stopped, or its process is still held.", "止められた実行か、処理がまだ残っているため、再開できません。");
    case "active": return t("Can't resume: the run is still active.", "実行がまだ動いているため、再開できません。");
    default: return t("Can't resume this run.", "この実行は再開できません。");
  }
}

/** Reads `resume` from the run detail for a stopped run; re-reads when the run or the resume attempt changes. */
export function useRunResume(run: Run | undefined, onLoadRunDetail: ((runID: string) => Promise<RunDetail>) | undefined, resumingRunID: string): RunResume | null | undefined {
  return useRunControls(run, onLoadRunDetail, resumingRunID).resume;
}

/**
 * Reads `resume` and `retry` from one run-detail request. Each is undefined
 * while it is being read and null when the server did not report it.
 */
export function useRunControls(run: Run | undefined, onLoadRunDetail: ((runID: string) => Promise<RunDetail>) | undefined, attemptKey: string): { resume: RunResume | null | undefined; retry: RunRetry | null | undefined } {
  const [state, setState] = useState<{ key: string; resume: RunResume | null; retry: RunRetry | null }>({ key: "", resume: null, retry: null });
  const stopped = !!run && ["failed", "cancelled", "completed", "interrupted_unknown"].includes(run.Status);
  const key = run && stopped ? `${run.ID}:${run.Status}:${run.UpdatedAt}:${attemptKey}` : "";
  useEffect(() => {
    if (!key || !run || !onLoadRunDetail) return;
    let live = true;
    onLoadRunDetail(run.ID)
      .then((detail) => { if (live) setState({ key, resume: detail.resume ?? null, retry: detail.retry ?? null }); })
      .catch(() => { if (live) setState({ key, resume: null, retry: null }); });
    return () => { live = false; };
    // The key already holds the run fields that matter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  if (!key || !onLoadRunDetail) return { resume: null, retry: null };
  return state.key === key ? { resume: state.resume, retry: state.retry } : { resume: undefined, retry: undefined };
}

/** What the run footer offers for retrying a failed run from the step that failed. */
export type RetryOffer =
  | { kind: "button"; failedTool: string }
  | { kind: "blocked"; reason: string }
  | { kind: "retried"; runID: string }
  | { kind: "unknown" };

const RETRY_BLOCKING = new Set(["open_intents", "session_busy", "workspace_missing", "active", "newer_run"]);

/** `retry` undefined = still reading; null = the server does not report retryability. */
export function retryOffer(run: Run, retry: RunRetry | null | undefined): RetryOffer | null {
  if (run.Status !== "failed" || retry === undefined) return null;
  if (retry === null) return { kind: "unknown" };
  if (retry.eligible) return { kind: "button", failedTool: retry.failed_tool || "" };
  if (retry.reason === "already_retried" && retry.retried_run_id) return { kind: "retried", runID: retry.retried_run_id };
  if (retry.reason && RETRY_BLOCKING.has(retry.reason)) return { kind: "blocked", reason: retry.reason };
  return null;
}

export function retryReasonText(reason: string, t: T): string {
  switch (reason) {
    case "open_intents": return t("Can't retry yet: a tool's outcome is still unknown. Check it first.", "まだ再試行できません。結果の分からないツールがあります。先に確かめてください。");
    case "session_busy": return t("Can't retry while another run in this conversation is queued or running.", "この会話で別の実行が待機中か実行中のため、再試行できません。");
    case "newer_run": return t("Can't retry: a later run already continued this conversation.", "この会話は後の実行で続いているため、再試行できません。");
    case "workspace_missing": return t("Can't retry: the project folder is gone.", "プロジェクトのフォルダーが見つからないため、再試行できません。");
    case "active": return t("Can't retry: the run is still active.", "実行がまだ動いているため、再試行できません。");
    default: return t("Can't retry this run.", "この実行は再試行できません。");
  }
}

/** A stop caused by the wall-clock limit reads as such, with the limit when known. */
export function timeLimitText(run: Run, t: T): string {
  if (run.StopReason !== "wall-clock") return "";
  const minutes = run.TimeoutMS ? Math.round(run.TimeoutMS / 60000) : 0;
  return minutes > 0
    ? t(`Stopped at the ${minutes}-minute time limit.`, `${minutes}分の時間上限で停止しました。`)
    : t("Stopped at the time limit.", "時間上限で停止しました。");
}
