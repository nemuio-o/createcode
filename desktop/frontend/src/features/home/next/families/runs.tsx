import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import type { Run, Session } from "../../../../api";
import { occurrenceText, repeatText } from "../../../app/scheduleWords";
import FitList, { type FitItem } from "../FitList";
import { Bars, type Dial, Dials, type HeatRow, Heatmap, Meter, ResultMark, SplitBar, type TimeBandRow, TimeBands, type Tone } from "../charts";
import { projectKey } from "../gitSummary";
import type { Cells } from "../gridLayout";
import type { WidgetKindId } from "../widgetKinds";
import type { ChipTone, NextHomeActions, NextHomeData, Translate, WidgetCtx, WidgetImpl, WidgetView } from "../widgetTypes";
import {
  ago, clock, DAY, dialsFit, DONE, ENDED, feedIn, HOUR, isOneByOne, localDay, MINUTE, ms, projectName, recentSessions, countOf, resultParts, resultTone, resultWord,
  RUNNING, sessionFolder, sessionProjectName, sessionTitle, STUCK_AFTER, topLevelRuns, twoLineRowsFit, rowsFit, UNKNOWN, updatedText, WAITING,
} from "../widgetUtils";

// Runs family: running, run-silence, scheduled, results, outcome-mix, resume, activity, timeline.
// Each widget answers one question; a bigger size shows more of the same answer.

/** The run list behind activity and outcome-mix (wider than /status). */
export const RUNS_PATH = "/runs?limit=200";
const RUNS_LIMIT = 200;
/** /status lists at most this many runs. */
const STATUS_LIMIT = 100;
export const SCHEDULES_PATH = "/schedules?status=active";

// ---------- shared helpers (local to the family) ----------

function firstLine(text: string | undefined) {
  const line = (text || "").split("\n").map((part) => part.trim()).find(Boolean) || "";
  return line.length > 120 ? `${line.slice(0, 119)}…` : line;
}

/** Top-level runs that are not background jobs. */
function workRuns(runs: readonly Run[]) {
  return topLevelRuns(runs).filter((run) => run.Kind !== "job");
}

const startOf = (run: Run) => ms(run.CreatedAt || run.UpdatedAt);
const endOf = (run: Run) => ms(run.EndedAt || run.UpdatedAt);

function threadName(data: NextHomeData, run: Run, t: Translate) {
  return sessionTitle(data, run.SessionID, firstLine(run.Prompt) || t("Untitled thread", "無題のスレッド"));
}

function runProject(data: NextHomeData, run: Run) {
  return run.CWD ? projectName(data, run.CWD) : sessionProjectName(data, run.SessionID);
}

/** Runs that stand still until the user answers an approval or a question. A plan that waits holds no run. */
function deciding(data: NextHomeData) {
  const runs = new Set<string>();
  const sessions = new Set<string>();
  for (const approval of data.approvals) {
    if (approval.status !== "pending") continue;
    if (approval.run_id) runs.add(approval.run_id); else sessions.add(approval.session);
  }
  for (const question of data.questions ?? []) {
    if (question.status && question.status !== "pending") continue;
    if (question.run_id) runs.add(question.run_id); else sessions.add(question.session);
  }
  return (run: Run) => runs.has(run.ID) || sessions.has(run.SessionID);
}

function minutesText(duration: number, t: Translate) {
  const minutes = Math.max(0, Math.floor(duration / MINUTE));
  if (minutes < 60) return t(`${minutes} min`, `${minutes} 分`);
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest ? t(`${hours} h ${rest} min`, `${hours} 時間 ${rest} 分`) : t(`${hours} h`, `${hours} 時間`);
}

/** Time of day, with the date when it is not today. */
function whenText(time: number, now: number) {
  const date = new Date(time);
  if (localDay(time) === localDay(now)) return clock(time);
  return `${date.getMonth() + 1}/${date.getDate()} ${clock(time)}`;
}

function untilText(time: number, now: number, t: Translate) {
  const minutes = Math.round((time - now) / MINUTE);
  if (minutes <= 0) return t("due now", "まもなく");
  if (minutes < 60) return t(`in ${minutes} min`, `${minutes} 分後`);
  const hours = Math.round(minutes / 60);
  if (hours < 24) return t(`in ${hours} h`, `${hours} 時間後`);
  const days = Math.round(hours / 24);
  return t(`in ${days} d`, `${days} 日後`);
}

/** Minutes or hours short enough for a dial: "18m", "1.3h". */
const dialTime = (duration: number) => duration < HOUR ? `${Math.floor(duration / MINUTE)}m` : `${(duration / HOUR).toFixed(1)}h`;

const failed = (actions: NextHomeActions, message: string): WidgetView => ({ state: "failed", message, retry: actions.refresh });

/** The common gate for widgets that read runs from /status. */
function runsGate(data: NextHomeData, actions: NextHomeActions, t: Translate): WidgetView | null {
  if (!data.connected && data.runState !== "ready") return { state: "unavailable", message: t("Not connected to the server.", "サーバーに接続していません。") };
  if (data.runState === "failed") return failed(actions, t("Runs could not be read.", "実行の一覧を読めませんでした。"));
  if (data.loading || data.runState === "loading") return { state: "loading" };
  return null;
}

function staleNote(data: NextHomeData, t: Translate) {
  return data.connected ? undefined : t("Not connected. Showing the last known state.", "未接続です。最後に分かった状態を表示しています。");
}

const chipFor = (tone: Tone): ChipTone => tone === "done" ? "done" : tone === "failed" ? "failed" : tone === "unclear" ? "needs" : tone === "running" ? "running" : "neutral";

/** Runs for counting over days: the /runs feed, else /status with a note. */
function loadedRuns(data: NextHomeData, t: Translate):
  | { state: "loading" } | { state: "failed" } | { state: "ready"; runs: Run[]; since: number; partial?: string; updated?: number } {
  const feed = feedIn(data, RUNS_PATH);
  // On a project Home the feed is not scoped; keep only this project's runs.
  const scoped = (runs: readonly Run[]) => {
    if (!data.title || !data.project) return [...runs];
    const key = projectKey(data.project);
    const ids = new Set(data.sessions.map((session) => session.id));
    return runs.filter((run) => ids.has(run.SessionID) || (!!run.CWD && projectKey(run.CWD) === key));
  };
  if (feed?.state === "ready") {
    const items = (feed.value as { items?: Run[] } | null)?.items ?? [];
    const truncated = items.length >= RUNS_LIMIT;
    const since = truncated ? Math.min(...items.map(startOf).filter(Boolean)) : 0;
    return { state: "ready", runs: workRuns(scoped(items)), since, partial: truncated ? t(`Only the latest ${RUNS_LIMIT} runs are counted.`, `直近 ${RUNS_LIMIT} 件の実行だけを数えています。`) : undefined, updated: feed.fetchedAt };
  }
  if (feed?.state === "failed" && data.runState === "ready") {
    const truncated = data.runs.length >= STATUS_LIMIT;
    const since = truncated ? Math.min(...data.runs.map(startOf).filter(Boolean)) : 0;
    return { state: "ready", runs: workRuns(data.runs), since, partial: t("The run history could not be read; only the runs on this screen are counted.", "実行の履歴を読めなかったため、この画面の実行だけを数えています。") };
  }
  if (feed?.state === "failed") return { state: "failed" };
  return { state: "loading" };
}

/** A Stop button that asks "Stop this run?" in place before stopping. */
function StopControl({ name, onStop, t }: { name: string; onStop: () => void; t: Translate }) {
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const keep = useRef<HTMLButtonElement>(null);
  const wasAsking = useRef(false);
  useEffect(() => {
    if (asking) keep.current?.focus();
    else if (wasAsking.current) opener.current?.focus();
    wasAsking.current = asking;
  }, [asking]);
  const escape = (event: KeyboardEvent) => { if (event.key === "Escape") { event.stopPropagation(); setAsking(false); } };
  if (!asking) return <button ref={opener} type="button" className="secondary nh-row-action" aria-label={t(`Stop ${name}`, `${name}を止める`)} onClick={() => setAsking(true)}>{t("Stop", "止める")}</button>;
  return <span className="nh-row-with-action" role="group" aria-label={t(`Stop ${name}?`, `${name}を止めますか？`)}>
    <small className="nh-row-meta">{t("Stop this run?", "止めますか？")}</small>
    <button type="button" className="danger nh-row-action" onKeyDown={escape} onClick={() => { setAsking(false); onStop(); }}>{t("Stop", "止める")}</button>
    <button ref={keep} type="button" className="secondary nh-row-action" onKeyDown={escape} onClick={() => setAsking(false)}>{t("Keep running", "続ける")}</button>
  </span>;
}

const wide = (cells: Cells) => cells.w >= 4;
/** 1x1 and one-column shapes show only the headline. */
const headlineOnly = (cells: Cells) => isOneByOne(cells) || cells.w === 1;

// ---------- running ----------

function runningView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const gate = runsGate(data, actions, t);
  if (gate) return gate;
  const runs = workRuns(data.runs);
  const isDeciding = deciding(data);
  const active = runs.filter((run) => RUNNING.has(run.Status)).sort((a, b) => startOf(a) - startOf(b));
  const queued = runs.filter((run) => WAITING.has(run.Status)).sort((a, b) => startOf(a) - startOf(b));
  // A run that waits for a decision has stopped moving: it is counted apart, as everywhere else.
  const moving = active.filter((run) => !isDeciding(run));
  const held = active.length - moving.length;
  const answer = String(moving.length);
  const answerNote = [held ? t(`${held} waiting for you`, `判断待ち ${held}`) : "", queued.length ? t(`${queued.length} queued`, `順番待ち ${queued.length}`) : ""].filter(Boolean).join(" · ") || undefined;
  const answerLabel = [t(`${moving.length} running`, `実行中 ${moving.length}`), answerNote].filter(Boolean).join(t(", ", "、"));
  const head = { answer, answerLabel, answerNote, tone: (moving.length ? "running" : "neutral") as ChipTone, partial: staleNote(data, t) };
  if (!active.length && !queued.length) return { state: "empty", ...head, message: t("Nothing is running.", "動いている実行はありません。") };
  const rows = [...active, ...queued];
  const word = (run: Run) => isDeciding(run) ? t("Waiting for a decision", "判断待ち") : RUNNING.has(run.Status) ? t("Running", "実行中") : t("Queued", "待ち");
  const elapsed = (run: Run) => startOf(run) ? Math.max(0, data.now - startOf(run)) : -1;
  const longest = Math.max(HOUR, ...active.map(elapsed));
  const top = moving.length ? elapsed(moving[0]) : -1;
  // One line per run: how long it has run is the bar and the minutes; a state is written only when it is not simply running.
  const row = (run: Run, detailed: boolean) => {
    const title = threadName(data, run, t);
    const project = runProject(data, run);
    const children = detailed ? data.runs.filter((child) => child.ParentRunID === run.ID).length : 0;
    const extra = detailed ? [firstLine(run.Prompt), run.AgentName || "", children ? t(children === 1 ? "1 sub-agent" : `${children} sub-agents`, `サブエージェント ${children}`) : ""].filter(Boolean).join(" · ") : "";
    const decidingRow = isDeciding(run);
    const plain = RUNNING.has(run.Status) && !decidingRow;
    const time = elapsed(run);
    return <button type="button" className="nh-row" data-thread-id={run.SessionID} title={title} onClick={() => actions.openSession(run.SessionID)}>
      <span className="nh-row-main nh-row-line"><strong>{title}</strong><small>{plain && <span className="sr-only">{word(run)} </span>}{[plain ? "" : word(run), project].filter(Boolean).join(" · ")}</small>{extra && <small className="nh-row-extra">{extra}</small>}</span>
      {RUNNING.has(run.Status) && time >= 0 && <Meter share={time / longest} tone={decidingRow ? "needs" : "accent"} />}
      <span className="nh-row-meta">{RUNNING.has(run.Status) && time >= 0 ? minutesText(time, t) : UNKNOWN}</span>
    </button>;
  };
  if (headlineOnly(cells)) return { state: "ready", ...head };
  if (cells.h === 1) {
    const oldest = active[0] ?? queued[0];
    return { state: "ready", ...head, children: <ul className="nh-rows"><li>{row(oldest, false)}</li></ul> };
  }
  const detailed = wide(cells) && cells.h >= 3;
  const items: FitItem[] = rows.slice(0, detailed ? twoLineRowsFit(cells.h) : rowsFit(cells.h) + 1).map((run) => {
    const stoppable = wide(cells) && !!actions.stopRun && RUNNING.has(run.Status) && !isDeciding(run);
    if (!stoppable) return { key: run.ID, node: row(run, detailed) };
    return { key: run.ID, className: "nh-row-with-action", node: <>{row(run, detailed)}<StopControl name={threadName(data, run, t)} onStop={() => actions.stopRun?.(run)} t={t} /></> };
  });
  return {
    state: "ready", ...head, lead: "count",
    answerNote: [top >= 0 ? t(`longest ${minutesText(top, t)}`, `最長 ${minutesText(top, t)}`) : "", answerNote].filter(Boolean).join(" · ") || undefined,
    children: <FitList end={cells.h === 2} t={t} total={rows.length} items={items} />,
  };
}

// ---------- run-silence ----------

function silenceView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const gate = runsGate(data, actions, t);
  if (gate) return gate;
  const isDeciding = deciding(data);
  const running = workRuns(data.runs).filter((run) => RUNNING.has(run.Status));
  const waiting = running.filter(isDeciding).length;
  const quiet = (run: Run) => run.UpdatedAt ? Math.max(0, data.now - ms(run.UpdatedAt)) : -1;
  const shown = running.filter((run) => !isDeciding(run)).sort((a, b) => quiet(b) - quiet(a));
  const excluded = waiting ? t(waiting === 1 ? "1 run waiting for a decision is not counted." : `${waiting} runs waiting for a decision are not counted.`, `判断待ちの実行 ${waiting} 件は数えていません。`) : undefined;
  if (!shown.length) return { state: "empty", answer: UNKNOWN, partial: staleNote(data, t), message: excluded ? `${t("No other run is in progress.", "ほかに動いている実行はありません。")} ${excluded}` : t("No run is in progress.", "動いている実行はありません。") };
  const longest = shown[0];
  const top = quiet(longest);
  const answer = top < 0 ? UNKNOWN : minutesText(top, t);
  const late = top >= STUCK_AFTER;
  const head = {
    answer, tone: (late ? "warn" : "running") as ChipTone, partial: staleNote(data, t),
    answerLabel: top < 0 ? t("Time since the last update is unknown", "最後の更新からの時間は不明") : t(`Longest without an update: ${answer}${excluded ? `. ${excluded}` : ""}`, `更新のない最長の時間：${answer}${excluded ? `。${excluded}` : ""}`),
    answerTone: late ? "needs" as const : undefined,
    answerNote: late ? t("without an update", "更新なし") : undefined,
  };
  if (headlineOnly(cells)) return { state: "ready", ...head };
  const open = (run: Run) => () => actions.openSession(run.SessionID);
  if (cells.h === 1) {
    const title = threadName(data, longest, t);
    return { state: "ready", ...head, children: <ul className="nh-rows"><li><button type="button" className="nh-row" data-thread-id={longest.SessionID} title={title} onClick={open(longest)}>
      <span className="nh-row-main"><strong>{title}</strong><small>{runProject(data, longest) || UNKNOWN}</small></span>
    </button></li></ul> };
  }
  const stoppable = cells.w >= 3 && cells.h >= 3 && actions.stopRun ? shown.filter((run) => quiet(run) >= STUCK_AFTER) : [];
  const dials: Dial[] = shown.slice(0, dialsFit({ w: cells.w, h: stoppable.length ? cells.h - 1 : cells.h })).map((run) => {
    const value = quiet(run);
    const text = value < 0 ? UNKNOWN : minutesText(value, t);
    return {
      key: run.ID, label: threadName(data, run, t), sub: runProject(data, run) || undefined, value: value < 0 ? UNKNOWN : dialTime(value),
      fraction: value < 0 ? undefined : value / STUCK_AFTER, tone: value >= STUCK_AFTER ? "needs" : "running",
      spoken: [runProject(data, run), value < 0 ? t("time since the last update is unknown", "最後の更新からの時間は不明") : t(`${text} without an update`, `更新なし ${text}`)].filter(Boolean).join(", "),
      onClick: open(run),
    };
  });
  const hidden = shown.length - dials.length;
  return {
    state: "ready", ...head, lead: "line", answerNote: undefined,
    children: <div className="nh-chart-stack">
      <Dials dials={dials} label={t("Time since each running run last updated, longest first; a full ring is 10 minutes", "動いている実行ごとの最後の更新からの時間（長い順、1 周で 10 分）")} />
      {hidden > 0 && <p className="nh-note">{t(`${hidden} more`, `ほか ${hidden} 件`)}</p>}
      {stoppable.length > 0 && <ul className="nh-rows" aria-label={t("Runs without an update for over 10 minutes", "10 分以上更新のない実行")}>{stoppable.slice(0, 3).map((run) => <li key={run.ID} className="nh-row-with-action">
        <span className="nh-row-main"><small>{threadName(data, run, t)}</small></span>
        <StopControl name={threadName(data, run, t)} onStop={() => actions.stopRun?.(run)} t={t} />
      </li>)}</ul>}
      {excluded && <p className="nh-note nh-note-line" title={excluded}>{excluded}</p>}
    </div>,
  };
}

// ---------- scheduled ----------

type Schedule = {
  ID: string; SessionID: string; Cwd?: string; Prompt?: string; RunAt: number; Status: string;
  Recurrence?: string; Every?: number; StopAfter?: number; StopAt?: number; Occurrence?: number;
};

function cadenceText(item: Schedule, now: number, t: Translate) {
  const parts: string[] = [];
  if (item.Recurrence) {
    parts.push(repeatText(item.Recurrence, item.Every, t));
    if (item.StopAt) parts.push(t(`until ${whenText(ms(item.StopAt), now)}`, `${whenText(ms(item.StopAt), now)}まで`));
    else if (item.StopAfter) parts.push(occurrenceText(item.Occurrence, item.StopAfter, t));
  } else parts.push(t("Once", "1 回"));
  return parts.join(" · ");
}

function scheduledView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const feed = feedIn(data, SCHEDULES_PATH);
  if (!data.connected && feed?.state !== "ready") return { state: "unavailable", message: t("Not connected to the server.", "サーバーに接続していません。") };
  if (!feed || feed.state === "loading") return { state: "loading" };
  if (feed.state === "failed") {
    if (feed.status === 404 || feed.status === 501) return { state: "unavailable", message: t("Scheduling is not available on this server.", "このサーバーでは予約を使えません。") };
    return failed(actions, t("Schedules could not be read.", "予約を読めませんでした。"));
  }
  const items = ((feed.value as { items?: Schedule[] } | null)?.items ?? []).filter((item) => item.Status === "pending").sort((a, b) => ms(a.RunAt) - ms(b.RunAt));
  const updated = updatedText(feed.fetchedAt, data.now, t);
  if (!items.length) return { state: "empty", updated, message: t("Nothing is scheduled.", "予約はありません。") };
  const name = (item: Schedule) => sessionTitle(data, item.SessionID, firstLine(item.Prompt) || t("Untitled thread", "無題のスレッド"));
  const project = (item: Schedule) => item.Cwd ? projectName(data, item.Cwd) : sessionProjectName(data, item.SessionID);
  const next = items[0];
  const answer = untilText(ms(next.RunAt), data.now, t);
  const head = {
    answer: isOneByOne(cells) ? answer : whenText(ms(next.RunAt), data.now), answerLabel: t(`Next run ${answer}: ${name(next)}. ${items.length} scheduled.`, `次の実行は${answer}：${name(next)}。予定 ${items.length} 件。`),
    answerNote: isOneByOne(cells) || cells.w === 1 ? name(next) : answer, tone: "neutral" as ChipTone, updated,
  };
  if (headlineOnly(cells)) return { state: "ready", ...head };
  const row = (item: Schedule, detailed: boolean) => {
    const title = name(item);
    const extra = detailed ? [cadenceText(item, data.now, t), firstLine(item.Prompt)].filter(Boolean).join(" · ") : "";
    return <button type="button" className="nh-row" data-thread-id={item.SessionID} title={title} onClick={() => (actions.openSchedules ?? actions.openSession)(item.SessionID)}>
      <span className="nh-row-main"><strong>{title}</strong><small>{project(item) || UNKNOWN}</small>{extra && <small>{extra}</small>}</span>
      {item !== next && <span className="nh-row-meta">{whenText(ms(item.RunAt), data.now)}</span>}
    </button>;
  };
  if (cells.h === 1) return { state: "ready", ...head, children: <ul className="nh-rows"><li>{row(next, false)}</li></ul> };
  const detailed = wide(cells);
  return { state: "ready", ...head, children: <FitList end={cells.h === 2} t={t} total={items.length} items={items.slice(0, twoLineRowsFit(cells.h)).map((item) => ({ key: item.ID, node: row(item, detailed) }))} /> };
}

// ---------- results ----------

function resultsView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const gate = runsGate(data, actions, t);
  if (gate) return gate;
  const ended = workRuns(data.runs).filter((run) => ENDED.has(run.Status)).sort((a, b) => endOf(b) - endOf(a));
  if (!ended.length) return { state: "empty", partial: staleNote(data, t), message: t("No run has finished yet.", "まだ終わった実行はありません。") };
  // The newest run of a thread whose plan still waits has no result yet: it waits for the user.
  const newest = new Set<string>();
  const handedIn = new Set(ended.filter((run) => !newest.has(run.SessionID) && !!newest.add(run.SessionID) && (data.plans ?? []).some((plan) => plan.session === run.SessionID)).map((run) => run.ID));
  const wordOf = (run: Run) => handedIn.has(run.ID) ? t("Waiting for a decision", "判断待ち") : resultWord(run, t);
  const latest = ended[0];
  const latestWord = wordOf(latest);
  const latestTitle = threadName(data, latest, t);
  const latestAgo = ago(endOf(latest), data.now, t);
  const tone: ChipTone = handedIn.has(latest.ID) ? "needs" : chipFor(resultTone(latest));
  const open = (run: Run) => () => actions.openSession(run.SessionID);
  const row = (run: Run, detailed: boolean) => {
    const title = threadName(data, run, t);
    const reason = detailed && !DONE.has(run.Status) ? [firstLine(run.Error || run.StopReason), firstLine(run.Prompt)].filter(Boolean).join(" · ") : "";
    return <button type="button" className="nh-row" data-thread-id={run.SessionID} title={title} data-result={handedIn.has(run.ID) ? undefined : resultTone(run)} onClick={open(run)}>
      {handedIn.has(run.ID) ? <span className="nh-needs-mark" aria-hidden="true" /> : <ResultMark tone={resultTone(run)} />}
      <span className="nh-row-main"><strong>{title}</strong><small>{[wordOf(run), runProject(data, run)].filter(Boolean).join(" · ")}</small>{reason && <small>{reason}</small>}</span>
      <span className="nh-row-meta"><span className="sr-only">{t("Ended", "終了")} </span>{whenText(endOf(run), data.now)}</span>
    </button>;
  };
  const latestHead = {
    answer: latestWord, tone, answerNote: latestAgo, partial: staleNote(data, t),
    answerLabel: t(`Latest result: ${latestWord}, ${latestTitle}, ${latestAgo}`, `最新の結果：${latestWord}、${latestTitle}、${latestAgo}`),
  };
  if (headlineOnly(cells)) return { state: "ready", ...latestHead, children: <button type="button" className="nh-row" data-thread-id={latest.SessionID} title={latestTitle} onClick={open(latest)}><span>{latestTitle}</span></button> };
  if (cells.h === 1) return { state: "ready", ...latestHead, answerNote: undefined, children: <ul className="nh-rows"><li>{row(latest, false)}</li></ul> };
  // The headline stays the latest result at every size (one vector); rows add more of the same list.
  const detailed = wide(cells);
  return {
    state: "ready", ...latestHead,
    children: <FitList end={cells.h === 2} t={t} total={ended.length} items={ended.slice(0, twoLineRowsFit(cells.h)).map((run) => ({ key: run.ID, node: row(run, detailed) }))} />,
  };
}

// ---------- outcome-mix ----------

function outcomeMixView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const loaded = loadedRuns(data, t);
  if (loaded.state === "loading") return !data.connected ? { state: "unavailable", message: t("Not connected to the server.", "サーバーに接続していません。") } : { state: "loading" };
  if (loaded.state === "failed") return failed(actions, t("Runs could not be read.", "実行の一覧を読めませんでした。"));
  const from = data.now - DAY;
  const day = loaded.runs.filter((run) => ENDED.has(run.Status) && endOf(run) >= from);
  const partial = loaded.since > from ? loaded.partial : loaded.partial && loaded.updated === undefined ? loaded.partial : undefined;
  const updated = updatedText(loaded.updated, data.now, t);
  if (!day.length) return { state: "empty", answer: UNKNOWN, partial, updated, message: t("No run finished in the last 24 hours.", "この 24 時間に終わった実行はありません。") };
  const parts = resultParts(day, t);
  const done = countOf(day, "done");
  const total = day.length;
  const head = {
    answer: `${done} / ${total}`, answerNote: t("done", "完了"), partial, updated,
    answerLabel: t(`${done} of ${total} runs done in the last 24 hours, ${parts.slice(1).map((part) => `${part.value} ${part.label.toLowerCase()}`).join(", ")}`, `24 時間に終わった ${total} 件のうち ${parts.map((part) => `${part.label} ${part.value}`).join("、")}`),
  };
  const label = t("Results in the last 24 hours", "24 時間の結果の割合");
  if (headlineOnly(cells)) return { state: "ready", ...head };
  // One row has no room for a zero beside four names.
  const bar = <SplitBar parts={cells.h === 1 && parts.length > 3 ? parts.filter((part) => part.value > 0) : parts} label={label} />;
  // Wider or taller than 2x2, the same results are also drawn per project.
  if (cells.h === 1) return { state: "ready", ...head, lead: "line", answerNote: undefined, children: bar };
  if (cells.w < 4 && cells.h < 3) return { state: "ready", ...head, children: <div className="nh-foot-end">{bar}</div> };
  const groups = new Map<string, Run[]>();
  for (const run of day) {
    const key = run.CWD ? projectKey(run.CWD) : "";
    groups.set(key, [...(groups.get(key) ?? []), run]);
  }
  const ordered = [...groups.entries()].sort((a, b) => countOf(b[1], "failed") - countOf(a[1], "failed") || countOf(b[1], "unclear") - countOf(a[1], "unclear") || b[1].length - a[1].length);
  const limit = Math.max(2, Math.min(6, cells.w >= 4 ? (cells.w - 2) * 2 : cells.w * 2));
  const columns = ordered.slice(0, limit).map(([key, runs]) => {
    const name = key ? projectName(data, runs[0].CWD) || t("Temporary workspace", "一時フォルダ") : t("No project", "プロジェクトなし");
    return { label: name, short: name, values: parts.map((part) => countOf(runs, part.tone)) };
  });
  const hidden = ordered.length - columns.length;
  return {
    state: "ready", ...head,
    children: <div className="nh-chart-stack">
      {bar}
      <div className="nh-chart-stack">
        <Bars columns={columns} tones={parts.map((part) => part.tone)} names={parts.map((part) => part.label)} label={t("Results by project in the last 24 hours, most failures first", "プロジェクトごとの結果（24 時間、失敗の多い順）")} />
        {hidden > 0 && <p className="nh-note">{t(hidden === 1 ? "1 more project" : `${hidden} more projects`, `ほか ${hidden} プロジェクト`)}</p>}
      </div>
    </div>,
  };
}

// ---------- resume ----------

function resumeView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  if (data.loading) return { state: "loading" };
  const all = recentSessions(data);
  if (!data.connected && !all.length) return { state: "unavailable", message: t("Not connected to the server.", "サーバーに接続していません。") };
  const busy = new Set<string>();
  for (const run of workRuns(data.runs)) if (RUNNING.has(run.Status) || WAITING.has(run.Status)) busy.add(run.SessionID);
  for (const approval of data.approvals) if (approval.status === "pending") busy.add(approval.session);
  for (const question of data.questions ?? []) if (!question.status || question.status === "pending") busy.add(question.session);
  const idle = all.filter((session) => !busy.has(session.id));
  const partial = data.runState === "failed" ? t("Runs could not be read, so some of these threads may still be running.", "実行の一覧を読めなかったため、動いているスレッドが混じっているかもしれません。") : staleNote(data, t);
  if (!idle.length) return { state: "empty", partial, message: all.length ? t("Every thread is running or waiting for a decision.", "すべてのスレッドが動いているか判断待ちです。") : t("No thread yet.", "まだスレッドはありません。") };
  const untitled = t("Untitled thread", "無題のスレッド");
  const title = (session: Session) => session.title?.trim() || untitled;
  const project = (session: Session) => { const folder = sessionFolder(data, session); return folder ? projectName(data, folder) : ""; };
  const latest = idle[0];
  const when = ago(latest.updated_at, data.now, t);
  const head = { answer: when, partial, lead: "line" as const, answerLabel: t(`Last touched ${when}: ${title(latest)}`, `最後に触ったのは${when}：${title(latest)}`) };
  const open = (session: Session) => () => actions.openSession(session.id);
  const row = (session: Session, showProject: boolean) => <button type="button" className="nh-row" data-thread-id={session.id} title={title(session)} onClick={open(session)}>
    <span className="nh-row-main"><strong>{title(session)}</strong>{showProject && <small>{project(session) || t("No project", "プロジェクトなし")}</small>}</span>
    <span className="nh-row-meta">{ago(session.updated_at, data.now, t)}</span>
  </button>;
  if (headlineOnly(cells)) return { state: "ready", ...head, children: <button type="button" className="nh-row" data-thread-id={latest.id} title={title(latest)} onClick={open(latest)}><span>{title(latest)}</span></button> };
  if (cells.h === 1) return { state: "ready", ...head, children: <ul className="nh-rows"><li>{row(latest, true)}</li></ul> };
  if (!(wide(cells) && cells.h >= 3)) return { state: "ready", ...head, children: <FitList className="nh-lead" t={t} total={idle.length} items={idle.slice(0, twoLineRowsFit(cells.h)).map((session) => ({ key: session.id, node: row(session, true) }))} /> };
  const shown = idle.slice(0, rowsFit(cells.h));
  const groups = new Map<string, Session[]>();
  for (const session of shown) {
    const key = projectKey(sessionFolder(data, session));
    groups.set(key, [...(groups.get(key) ?? []), session]);
  }
  const hidden = idle.length - shown.length;
  return {
    state: "ready", ...head,
    children: <div className="nh-groups">
      {[...groups].map(([key, sessions]) => {
        const heading = key ? project(sessions[0]) : t("No project", "プロジェクトなし");
        return <section key={key || "none"} aria-label={heading}><h3>{heading}</h3><ul className="nh-rows">{sessions.map((session) => <li key={session.id}>{row(session, false)}</li>)}</ul></section>;
      })}
      {hidden > 0 && <p className="nh-note">{t(`${hidden} more`, `ほか ${hidden} 件`)}</p>}
    </div>,
  };
}

// ---------- activity ----------

function activityView({ cells, data, actions, t, language }: WidgetCtx): WidgetView {
  const loaded = loadedRuns(data, t);
  if (loaded.state === "loading") return !data.connected ? { state: "unavailable", message: t("Not connected to the server.", "サーバーに接続していません。") } : { state: "loading" };
  if (loaded.state === "failed") return failed(actions, t("Runs could not be read.", "実行の一覧を読めませんでした。"));
  const starts = loaded.runs.map(startOf).filter(Boolean);
  const since = loaded.since;
  const todayStart = new Date(data.now); todayStart.setHours(0, 0, 0, 0);
  const today = starts.filter((start) => start >= todayStart.getTime()).length;
  // When the loaded window starts today, today's count is a lower bound.
  const lower = since > todayStart.getTime();
  const answer = lower ? `${today}+` : String(today);
  const updated = updatedText(loaded.updated, data.now, t);
  const head = {
    answer, tone: "neutral" as ChipTone, partial: loaded.partial, updated,
    answerLabel: lower ? t(`At least ${today} runs started today`, `今日始めた実行は ${today} 件以上`) : t(`${today} runs started today`, `今日始めた実行 ${today} 件`),
    answerNote: t("today", "今日"),
  };
  const missing = t("Not loaded", "未取得");
  if (headlineOnly(cells)) return { state: "ready", ...head };
  if (cells.h === 1) {
    const hourStart = new Date(data.now); hourStart.setMinutes(0, 0, 0);
    const columns = Array.from({ length: 24 }, (_, index) => {
      const from = hourStart.getTime() - (23 - index) * HOUR;
      const hour = new Date(from).getHours();
      return { label: t(`${hour}:00`, `${hour} 時`), short: "", missing: from < since, values: [starts.filter((start) => start >= from && start < from + HOUR).length] };
    });
    return { state: "ready", ...head, lead: "line", children: <Bars columns={columns} compact now missingLabel={missing} label={t("Runs started per hour, last 24 hours", "1 時間ごとに始めた実行の数（24 時間）")} /> };
  }
  // Three rows and taller: the same seven days split by hour, so the time of day shows as well as the count.
  if (cells.h >= 3) {
    const step = cells.w <= 2 ? 2 : 1;
    const rows: HeatRow[] = Array.from({ length: 7 }, (_, index) => {
      const date = new Date(todayStart); date.setDate(date.getDate() - (6 - index));
      const isToday = index === 6;
      const label = isToday ? t("Today", "今日") : date.toLocaleDateString(language || undefined, { weekday: "short", month: "numeric", day: "numeric" });
      const at = (hour: number) => new Date(date.getFullYear(), date.getMonth(), date.getDate(), hour).getTime();
      const count = starts.filter((start) => start >= at(0) && start < at(24)).length;
      return {
        key: localDay(date.getTime()), label, total: isToday ? answer : at(0) < since ? UNKNOWN : String(count),
        cells: Array.from({ length: 24 / step }, (_, slot) => {
          const from = at(slot * step), to = at((slot + 1) * step);
          const known = from >= since && from <= data.now;
          const value = known ? starts.filter((start) => start >= from && start < to).length : undefined;
          return { value, label: `${label} ${slot * step}:00 ${value === undefined ? (from > data.now ? UNKNOWN : missing) : t(`${value} started`, `${value} 件`)}` };
        }),
      };
    });
    return { state: "ready", ...head, children: <Heatmap rows={rows} label={t("Runs started by day and hour, last 7 days", "日と時刻ごとに始めた実行の数（7 日）")}
      ticks={[0, 6, 12, 18].map((hour) => ({ at: hour / step, label: t(`${hour}:00`, `${hour} 時`) }))} less="0" more={(max) => t(`${max} an hour`, `${max} 件`)} /> };
  }
  const days = cells.w >= 5 ? 14 : 7;
  const columns = Array.from({ length: days }, (_, index) => {
    const date = new Date(todayStart); date.setDate(date.getDate() - (days - 1 - index));
    const from = date.getTime();
    const next = new Date(date); next.setDate(next.getDate() + 1);
    const count = starts.filter((start) => start >= from && start < next.getTime()).length;
    const isToday = index === days - 1;
    const label = isToday ? t("Today", "今日") : `${date.getMonth() + 1}/${date.getDate()}`;
    // Past days not fully loaded are unknown ("—"), never 0; today keeps its lower bound.
    return { label, short: isToday ? t("Today", "今日") : String(date.getDate()), missing: !isToday && from < since, values: [count] };
  });
  return {
    state: "ready", ...head,
    children: <Bars columns={columns} now missingLabel={UNKNOWN} label={t(`Runs started per day, last ${days} days`, `1 日ごとに始めた実行の数（${days} 日）`)} />,
  };
}

// ---------- timeline ----------

function mergedTime(spans: readonly [number, number][]) {
  const sorted = [...spans].filter(([a, b]) => b > a).sort((a, b) => a[0] - b[0]);
  let total = 0; let start = 0; let end = 0;
  for (const [a, b] of sorted) {
    if (a > end) { total += end - start; start = a; end = b; } else end = Math.max(end, b);
  }
  return total + end - start;
}

function timelineView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const gate = runsGate(data, actions, t);
  if (gate) return gate;
  const hours = cells.w >= 6 ? 24 : cells.w >= 5 ? 12 : 6;
  const from = data.now - hours * HOUR;
  const end = (run: Run) => RUNNING.has(run.Status) ? data.now : endOf(run);
  const runs = workRuns(data.runs).filter((run) => (RUNNING.has(run.Status) || ENDED.has(run.Status)) && startOf(run) && startOf(run) <= data.now && end(run) >= from);
  const clip = (run: Run): [number, number] => [Math.max(from, startOf(run)), Math.min(data.now, end(run))];
  const truncated = data.runs.length >= STATUS_LIMIT && Math.min(...data.runs.map(startOf).filter(Boolean)) > from;
  const partial = truncated ? t(`Only the latest ${STATUS_LIMIT} runs are shown.`, `直近 ${STATUS_LIMIT} 件の実行だけを表示しています。`) : staleNote(data, t);
  if (!runs.length) return { state: "empty", partial, message: t(`No run was active in the last ${hours} hours.`, `この ${hours} 時間に動いた実行はありません。`) };
  const active = mergedTime(runs.map(clip));
  const activeText = minutesText(active, t);
  const head = {
    answer: activeText, answerNote: t(`of the last ${hours} h`, `この ${hours} 時間のうち`), partial,
    tone: (runs.some((run) => RUNNING.has(run.Status)) ? "running" : "neutral") as ChipTone,
    answerLabel: t(`Runs were active for ${activeText} of the last ${hours} hours`, `この ${hours} 時間のうち ${activeText}、実行が動いていました`),
  };
  const band = (run: Run) => {
    const title = threadName(data, run, t);
    const span = RUNNING.has(run.Status) ? t(`${clock(startOf(run))} to now`, `${clock(startOf(run))}〜今`) : `${clock(startOf(run))}–${clock(end(run))}`;
    return { key: run.ID, start: Math.max(from, startOf(run)), end: end(run), tone: "accent" as Tone, label: `${title}: ${span}` };
  };
  const rowFor = (key: string, name: string, group: Run[]): TimeBandRow => {
    const time = minutesText(mergedTime(group.map(clip)), t);
    return {
      key: key || "none", label: name,
      spoken: t(`${name}: active ${time}, ${group.length === 1 ? "1 run" : `${group.length} runs`}`, `${name}：${time}動いた、${group.length} 件`),
      bands: [...group].sort((a, b) => startOf(a) - startOf(b)).map(band),
    };
  };
  let rows: TimeBandRow[];
  let hidden = 0;
  if (cells.h === 1) rows = [rowFor("all", t("All projects", "すべて"), runs)];
  else {
    const groups = new Map<string, Run[]>();
    for (const run of runs) {
      const key = run.CWD ? projectKey(run.CWD) : "";
      groups.set(key, [...(groups.get(key) ?? []), run]);
    }
    const ordered = [...groups.entries()].sort((a, b) => mergedTime(b[1].map(clip)) - mergedTime(a[1].map(clip)));
    const limit = Math.max(1, rowsFit(cells.h) - 1);
    rows = ordered.slice(0, limit).map(([key, group]) => rowFor(key, key ? runProject(data, group[0]) : t("No project", "プロジェクトなし"), group));
    hidden = ordered.length - rows.length;
  }
  const every = hours === 6 ? 2 : hours === 12 ? 3 : 6;
  const first = new Date(from);
  first.setMinutes(0, 0, 0);
  while (first.getTime() < from || first.getHours() % every) first.setHours(first.getHours() + 1);
  const ticks: { at: number; label: string }[] = [];
  for (let tick = first.getTime(); tick < data.now - hours * HOUR * 0.08; tick += every * HOUR) ticks.push({ at: tick, label: clock(tick) });
  return {
    state: "ready", ...head, ...(cells.h === 1 ? { lead: "line" as const, answerNote: undefined } : {}),
    children: <div className="nh-chart-stack">
      <TimeBands rows={rows} from={from} to={data.now + hours * HOUR * 0.04} now={data.now} ticks={ticks} nowLabel={t("now", "今")}
        label={cells.h === 1 ? t(`When runs were active, last ${hours} hours`, `実行が動いていた時間帯（${hours} 時間）`) : t(`When runs were active by project, last ${hours} hours`, `プロジェクトごとの実行の時間帯（${hours} 時間）`)} />
      {hidden > 0 && <p className="nh-note">{t(hidden === 1 ? "1 more project" : `${hidden} more projects`, `ほか ${hidden} プロジェクト`)}</p>}
    </div>,
  };
}

const runsFeed = () => [RUNS_PATH];

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "running": { view: runningView },
  "run-silence": { view: silenceView },
  "scheduled": { view: scheduledView, feeds: () => [SCHEDULES_PATH] },
  "results": { view: resultsView },
  "outcome-mix": { view: outcomeMixView, feeds: runsFeed },
  "resume": { view: resumeView },
  "activity": { view: activityView, feeds: runsFeed },
  "timeline": { view: timelineView },
};

