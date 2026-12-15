import { useEffect, useRef, useState } from "react";
import type { Notice } from "../../../../api";
import { Dials, type Dial } from "../charts";
import FitList, { moreText } from "../FitList";
import type { WidgetKindId } from "../widgetKinds";
import type { NextHomeActions, NextHomeData, Translate, WidgetCtx, WidgetImpl, WidgetView } from "../widgetTypes";
import { dialsFit, UNKNOWN, approvalTarget, shortenPaths, clockDuration, isOneByOne, ms, rowsFit, sessionProjectName, sessionTitle, twoLineRowsFit, waitingItems, type Waiting } from "../widgetUtils";

// Decisions family: approvals (what waits), decision-wait (how long each waits), needs-check (unresolved failures).

/** Server default window for an approval or a question when expires_at is missing (agentrun.ApprovalTimeout / askTimeout). */
export const DEFAULT_DECISION_WINDOW = 300 * 1000;

const LINE_LIMIT = 120;
const META_LIMIT = 32;

const clip = (text: string, limit: number) => text.length > limit ? `${text.slice(0, limit - 1)}…` : text;
const joinParts = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(" · ");
const untitled = (t: Translate) => t("Untitled thread", "無題のスレッド");
const threadName = (data: NextHomeData, session: string, t: Translate) => sessionTitle(data, session, untitled(t));
const kindWord = (item: Waiting, t: Translate) => item.kind === "question" ? t("Question", "質問") : t("Approval", "承認");

/** Rows that fit, keeping room for the "N more" line when not all fit. */
function rowLimit(fit: number, total: number) {
  return total > fit ? Math.max(1, fit - 1) : fit;
}

/** Shared gate for approvals and questions: unavailable, loading, failed, or a partial note. */
function decisionGate(data: NextHomeData, actions: NextHomeActions, t: Translate): { view: WidgetView } | { partial?: string } {
  if (!data.connected) return { view: { state: "unavailable", message: t("Not connected to the server. Decisions are shown again when it connects.", "サーバーにつながっていません。つながると判断待ちをもう一度出します。") } };
  if (data.approvalsState === "loading" || data.questionsState === "loading") return { view: { state: "loading" } };
  if (data.approvalsState === "failed" && data.questionsState === "failed") {
    return { view: { state: "failed", message: t("Approvals and questions could not be read.", "承認と質問を読めませんでした。"), retry: actions.refresh } };
  }
  if (data.approvalsState === "failed") return { partial: t("Approvals could not be read; only questions are shown.", "承認を読めませんでした。質問だけを出しています。") };
  if (data.questionsState === "failed") return { partial: t("Questions could not be read; only approvals are shown.", "質問を読めませんでした。承認だけを出しています。") };
  return {};
}

/** Short title of a waiting item: the tool of an approval, the header (or text) of a question. */
function shortTitle(data: NextHomeData, item: Waiting, t: Translate) {
  if (item.kind === "approval") return data.approvals.find((approval) => approval.id === item.id)?.tool || t("Command", "コマンド");
  const question = data.questions?.find((entry) => entry.id === item.id)?.questions[0];
  return question?.header?.trim() || clip(item.label.replace(/\s+/g, " ").trim(), LINE_LIMIT);
}

/** Second line at wide sizes: the command / file an approval acts on, or the question text. */
function detailLine(data: NextHomeData, item: Waiting) {
  if (item.kind === "approval") return approvalTarget(data.approvals.find((approval) => approval.id === item.id)?.args ?? "");
  const question = data.questions?.find((entry) => entry.id === item.id)?.questions[0];
  return question?.header?.trim() ? clip(item.label.replace(/\s+/g, " ").trim(), LINE_LIMIT) : "";
}

// approvals: which approvals and questions wait for me.

function approvalsView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const gate = decisionGate(data, actions, t);
  if ("view" in gate) return gate.view;
  const waiting = waitingItems(data, t);
  const count = waiting.length;
  const head = { answer: String(count), answerLabel: t(`${count} waiting for your decision`, `${count} 件の判断待ち`), partial: gate.partial };
  if (!count) return { state: "empty", ...head, tone: "neutral", message: t("Nothing is waiting for your decision.", "判断を待っているものはありません。") };
  const ready = { state: "ready" as const, ...head, answerTone: "needs" as const, tone: "needs" as const };
  const oldest = waiting[0];

  if (isOneByOne(cells)) {
    return { ...ready, children: <button type="button" className="nh-row" onClick={() => actions.openSession(oldest.session)}
      aria-label={t(`Open the oldest waiting thread: ${threadName(data, oldest.session, t)}`, `一番古い判断待ちのスレッドを開く：${threadName(data, oldest.session, t)}`)}>
      <span className="nh-needs-mark" aria-hidden="true" />
      <span className="nh-row-main"><small>{t("waiting", "件の判断待ち")}</small></span>
    </button> };
  }

  const wide = cells.w >= 4 && cells.h >= 2;
  const row = (item: Waiting) => {
    const thread = threadName(data, item.session, t);
    const project = sessionProjectName(data, item.session);
    const title = `${kindWord(item, t)}: ${shortTitle(data, item, t)}`;
    const detail = wide ? detailLine(data, item) : "";
    const place = joinParts(thread, project);
    return <button type="button" className="nh-row" title={joinParts(item.label, place)} onClick={() => actions.openSession(item.session)}>
      <span className="nh-needs-mark" aria-hidden="true" />
      <span className="nh-row-main"><strong>{title}</strong><small>{wide ? detail || place : place}</small></span>
      {wide && detail && <span className="nh-row-meta">{joinParts(clip(thread, META_LIMIT), clip(project, META_LIMIT))}</span>}
    </button>;
  };

  if (cells.h === 1) return { ...ready, children: <ul className="nh-rows"><li>{row(oldest)}</li></ul> };
  const shown = waiting.slice(0, twoLineRowsFit(cells.h) + 2);
  return { ...ready, children: <FitList t={t} total={count} items={shown.map((item) => ({ key: item.key, node: row(item) }))} /> };
}

// decision-wait: how long each decision has waited, against its window.

export type WaitRow = { item: Waiting; waited?: number; window?: number };

export function waitRows(data: NextHomeData, t: Translate): WaitRow[] {
  return waitingItems(data, t).map((item) => {
    const start = ms(item.at);
    const end = ms(item.expiresAt);
    return { item, waited: start ? Math.max(0, data.now - start) : undefined, window: start && end > start ? end - start : undefined };
  }).sort((a, b) => (b.waited ?? -1) - (a.waited ?? -1));
}

/** "3:40 / 5:00"; unknown parts are "—". */
export function waitText(row: WaitRow) {
  return `${row.waited === undefined ? UNKNOWN : clockDuration(row.waited)} / ${row.window === undefined ? UNKNOWN : clockDuration(row.window)}`;
}

function waitSpoken(row: WaitRow, t: Translate) {
  const waited = row.waited === undefined ? t("unknown", "不明") : clockDuration(row.waited);
  const window = row.window === undefined ? t("an unknown limit", "不明な上限") : clockDuration(row.window);
  return t(`waited ${waited} of ${window}`, `${window} のうち ${waited} 待ち`);
}

function decisionWaitView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const gate = decisionGate(data, actions, t);
  if ("view" in gate) return gate.view;
  const rows = waitRows(data, t);
  if (!rows.length) return { state: "empty", answer: UNKNOWN, answerLabel: t("No wait time", "待ち時間なし"), tone: "neutral", partial: gate.partial, message: t("Nothing is waiting, so nothing is counting down.", "判断待ちがないので、待ち時間はありません。") };
  const longest = rows[0];
  const answer = longest.waited === undefined ? UNKNOWN : clockDuration(longest.waited);
  const ready = { state: "ready" as const, answer, answerLabel: t(`Longest wait ${answer}`, `最長の待ち ${answer}`), answerTone: "needs" as const, tone: "needs" as const, partial: gate.partial };
  const open = (row: WaitRow) => () => actions.openSession(row.item.session);

  if (isOneByOne(cells)) {
    return { ...ready, children: <button type="button" className="nh-row" onClick={open(longest)}
      aria-label={t(`Open ${threadName(data, longest.item.session, t)}, ${waitSpoken(longest, t)}`, `${threadName(data, longest.item.session, t)}を開く、${waitSpoken(longest, t)}`)}>
      <span className="nh-row-main"><small>{t("longest wait", "最長の待ち")}</small></span>
    </button> };
  }

  if (cells.h === 1) {
    return { ...ready, children: <ul className="nh-rows"><li>
      <button type="button" className="nh-row" title={threadName(data, longest.item.session, t)} onClick={open(longest)}>
        <span className="nh-row-main"><strong>{threadName(data, longest.item.session, t)}</strong></span>
        <span className="nh-row-meta">{waitText(longest)}</span>
      </button>
    </li></ul> };
  }

  const limit = dialsFit(cells);
  const dials: Dial[] = rows.slice(0, limit).map((row) => ({
    key: row.item.key,
    label: threadName(data, row.item.session, t),
    sub: row.window === undefined ? t("No time limit known", "上限は不明") : t(`of ${clockDuration(row.window)}`, `上限 ${clockDuration(row.window)}`),
    value: row.waited === undefined ? UNKNOWN : clockDuration(row.waited),
    fraction: row.waited === undefined || row.window === undefined ? undefined : row.waited / row.window,
    tone: "needs",
    spoken: `${joinParts(kindWord(row.item, t), sessionProjectName(data, row.item.session))}, ${waitSpoken(row, t)}`,
    onClick: open(row),
  }));
  const hidden = rows.length - dials.length;
  return { ...ready, children: <div className="nh-chart-stack">
    <Dials dials={dials} label={t("How long each decision has waited, against its time limit", "それぞれの判断が許された時間のうちどれだけ待っているか")} />
    {hidden > 0 && <p className="nh-note">{moreText(hidden, t)}</p>}
  </div> };
}

// needs-check: failed or interrupted runs nobody has marked as checked.

const INTERRUPTED = "run.interrupted";

/** Unresolved run failures (including interruptions), newest first, one per incident. */
export function openFailures(notices: readonly Notice[]): Notice[] {
  const seen = new Set<string>();
  return notices.filter((notice) => notice.category === "run_failure" && !notice.resolved_at)
    .sort((a, b) => ms(b.created_at) - ms(a.created_at))
    .filter((notice) => {
      const key = notice.incident_id || `notice:${notice.id}`;
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
}

export { shortenPaths };

function failureWord(notice: Notice, t: Translate) {
  return notice.type === INTERRUPTED ? t("Interrupted", "中断") : t("Failed", "失敗");
}

/** First line of the reason, at most 120 characters; interruptions use a fixed sentence. */
export function failureReason(notice: Notice, t: Translate) {
  if (notice.type === INTERRUPTED) return t("The run stopped before its result was saved.", "結果を保存する前に実行が止まりました。");
  const first = (notice.payload || "").split(/\r?\n/).find((line) => line.trim())?.trim() || "";
  return clip(shortenPaths(first).replace(/\s+/g, " "), LINE_LIMIT);
}

type ResolveStage = "idle" | "confirm" | "busy" | "error";

function ResolveControl({ notice, name, resolve, t }: { notice: Notice; name: string; resolve: (id: string) => Promise<void>; t: Translate }) {
  const [stage, setStage] = useState<ResolveStage>("idle");
  const confirmRef = useRef<HTMLButtonElement>(null);
  const markRef = useRef<HTMLButtonElement>(null);
  const moved = useRef(false);
  useEffect(() => {
    if (!moved.current) return;
    (stage === "confirm" ? confirmRef : markRef).current?.focus();
  }, [stage]);
  const go = (next: ResolveStage) => { moved.current = true; setStage(next); };
  const confirm = async () => {
    go("busy");
    try {
      await resolve(String(notice.id));
      go("idle");
    } catch {
      go("error");
    }
  };
  if (stage === "confirm" || stage === "busy") {
    return <>
      <button ref={confirmRef} type="button" className="nh-row-action" disabled={stage === "busy"} aria-label={t(`Confirm ${name} is checked`, `${name}を確認済みにする`)} onClick={() => void confirm()}>
        {stage === "busy" ? t("Saving", "保存中") : t("Confirm", "確定")}
      </button>
      <button type="button" className="secondary nh-row-action" disabled={stage === "busy"} onClick={() => go("idle")}>{t("Cancel", "やめる")}</button>
    </>;
  }
  return <>
    {stage === "error" && <span className="sr-only" role="alert">{t(`Could not mark ${name} as checked.`, `${name}を確認済みにできませんでした。`)}</span>}
    <button ref={markRef} type="button" className="secondary nh-row-action" aria-label={stage === "error" ? t(`Try again to mark ${name} as checked`, `${name}の確認済みをもう一度試す`) : t(`Mark ${name} as checked`, `${name}を確認した`)} onClick={() => go("confirm")}>
      {stage === "error" ? t("Try again", "もう一度") : t("Mark checked", "確認した")}
    </button>
  </>;
}

function needsCheckView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  if (!data.connected) return { state: "unavailable", message: t("Not connected to the server. Failed runs are shown again when it connects.", "サーバーにつながっていません。つながると失敗した実行をもう一度出します。") };
  if (data.noticesState === "loading") return { state: "loading" };
  if (data.noticesState === "failed") return { state: "failed", message: t("Failed runs could not be read.", "失敗した実行を読めませんでした。"), retry: actions.refresh };
  const failures = openFailures(data.notices);
  const count = failures.length;
  const head = { answer: String(count), answerLabel: t(`${count} runs need checking`, `${count} 件の確認が必要な実行`) };
  if (!count) return { state: "empty", ...head, tone: "neutral", message: t("No failed or interrupted runs are waiting to be checked.", "確認を待っている失敗・中断の実行はありません。") };
  const ready = { state: "ready" as const, ...head, tone: "warn" as const };
  const latest = failures[0];
  const open = (notice: Notice) => notice.session ? () => actions.openSession(notice.session) : actions.openNotice ? () => actions.openNotice?.(notice) : undefined;
  const name = (notice: Notice) => notice.session ? threadName(data, notice.session, t) : untitled(t);

  if (isOneByOne(cells)) {
    return { ...ready, children: <button type="button" className="nh-row" disabled={!open(latest)} onClick={open(latest)}
      aria-label={t(`Open the latest run to check: ${name(latest)}`, `確認が必要な最新の実行を開く：${name(latest)}`)}>
      <span className="nh-row-main"><small>{t("need checking", "件の確認が必要")}</small></span>
    </button> };
  }

  // The reason is what tells which run to open first, so every list size shows it; resolving needs the wider row.
  const wide = cells.w >= 4 && cells.h >= 2;
  const row = (notice: Notice) => {
    const project = notice.session ? sessionProjectName(data, notice.session) : "";
    const word = failureWord(notice, t);
    const small = cells.h >= 2 ? joinParts(project, failureReason(notice, t)) : joinParts(word, project);
    return <button type="button" className="nh-row" title={joinParts(word, name(notice), project, failureReason(notice, t))} disabled={!open(notice)} onClick={open(notice)}>
      <span className="nh-row-main"><strong>{cells.h >= 2 ? `${word}: ${name(notice)}` : name(notice)}</strong>{small && <small>{small}</small>}</span>
    </button>;
  };

  if (cells.h === 1) return { ...ready, children: <ul className="nh-rows"><li>{row(latest)}</li></ul> };
  const resolve = wide ? actions.resolveNotice : undefined;
  const shown = failures.slice(0, twoLineRowsFit(cells.h) + 2);
  return { ...ready, children: <FitList t={t} total={count} items={shown.map((notice) => ({
    key: notice.incident_id || String(notice.id),
    className: resolve ? "nh-row-with-action" : undefined,
    node: resolve ? <>{row(notice)}<ResolveControl notice={notice} name={name(notice)} resolve={resolve} t={t} /></> : row(notice),
  }))} /> };
}

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "approvals": { view: approvalsView },
  "decision-wait": { view: decisionWaitView },
  "needs-check": { view: needsCheckView },
};
