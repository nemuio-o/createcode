import { useState } from "react";
import type { Approval, Notice, PendingQuestion, Project, Run, Session } from "../../../api";
import { externalGithubURL, githubRunState, githubSetupHintJa, type GithubPullRequest, type GithubRun } from "../../workspace/githubModel";
import { addableView, type LocalLists } from "./addableWidgets";
import type { Feeds } from "./feeds";
import type { GithubSummary } from "./githubSummary";
import type { LocalNotes } from "./localNotes";
import { decisionAgeLabel } from "../../conversation/decisionAge";
import FitList from "./FitList";
import { Bars, DotStrip, HBars, ShareBar, TimeBands, type TimeBandRow, type Tone } from "./charts";
import { changeMark, middlePath, projectKey, uniqueByFolder, type GitLineStat, type GitSummary } from "./gitSummary";
import type { WidgetSize } from "./gridLayout";
import type { WidgetFrameProps } from "./WidgetFrame";
import type { WidgetKindId } from "./widgetKinds";

type Translate = (english: string, japanese: string) => string;

export type NextHomeData = {
  approvals: Approval[];
  /** Questions from the agent waiting for an answer (C2); they wait for the user like approvals. */
  questions?: PendingQuestion[];
  runs: Run[];
  sessions: Session[];
  projects: Project[];
  notices: Notice[];
  /** Session id to the project folder it belongs to, when it was moved off its cwd. */
  sessionProjects?: Record<string, string>;
  /** Git status by projectKey(path); missing means not asked for. */
  git?: Record<string, GitSummary>;
  /** Folder the Changes widget looks at; empty when not chosen yet. */
  changesProject?: string;
  /** Pull requests and runs for the Home project (the Changes project, else the first one). */
  github?: GithubSummary;
  /** To-dos and the note kept on this device. */
  notes?: LocalNotes;
  /** Read-only server feeds for the addable widgets on the Home, by feedKey(path). */
  feeds?: Feeds;
  /** Plans and backup records kept on this device. */
  lists?: LocalLists;
  /** Server data is still loading the first time. */
  loading: boolean;
  runState: "loading" | "ready" | "failed";
  connected: boolean;
  /** Heading of the title row: the project name on a project tab; "Home" otherwise. */
  title?: string;
  /** One line under the heading: the project folder on a project tab. */
  description?: string;
  now: number;
};

export type NextHomeActions = {
  openSession: (id: string) => void;
  newSection: () => void;
  openAllApprovals?: () => void;
  stopRun?: (run: Run) => void;
  refresh: () => void;
  openProject?: (path: string) => void;
  addProject?: () => void;
  chooseChangesProject?: (path: string) => void;
  openNotice?: (notice: Notice) => void;
  readAllNotices?: () => void;
  openSettings?: () => void;
};

export type WidgetView = Omit<WidgetFrameProps, "id" | "size" | "name"> & {
  /** The content is one line or less, so the board can give this widget's rows less height. */
  light?: boolean;
};

const RUNNING = new Set(["running"]);
const WAITING = new Set(["pending", "queued"]);
const FAILED = new Set(["failed", "interrupted_unknown"]);
const STOPPED = new Set(["cancelled"]);
const DONE = new Set(["completed"]);
const DAY = 24 * 60 * 60 * 1000;

const ms = (stamp: number | undefined) => !stamp ? 0 : stamp < 1e12 ? stamp * 1000 : stamp;
const rowsFor = (size: WidgetSize, small: number, medium: number, large: number) => size === "small" ? small : size === "medium" ? medium : large;

function sessionTitle(data: NextHomeData, id: string, fallback: string) {
  return data.sessions.find((session) => session.id === id)?.title?.trim() || fallback;
}

function elapsed(from: number, now: number, t: Translate) {
  const minutes = Math.max(0, Math.floor((now - ms(from)) / 60000));
  return minutes < 60 ? t(`${minutes} min`, `${minutes} 分`) : t(`${Math.floor(minutes / 60)} h ${minutes % 60} min`, `${Math.floor(minutes / 60)} 時間 ${minutes % 60} 分`);
}

/** One thing waiting for the user: a tool approval or an agent's question. */
type Waiting = { key: string; kind: "approval" | "question"; session: string; label: string; at?: number };

const TARGET_KEYS = ["command", "cmd", "file_path", "path", "pattern", "url", "query", "glob"];

/** What an approval acts on, in one line: the command, path or pattern from its arguments. */
export function approvalTarget(args: string): string {
  const raw = (args || "").trim();
  if (!raw) return "";
  let value: unknown = raw;
  try { value = JSON.parse(raw); } catch { /* plain text arguments */ }
  let text = "";
  if (typeof value === "string") text = value;
  else if (value && typeof value === "object" && !Array.isArray(value)) {
    const record = value as Record<string, unknown>;
    const key = TARGET_KEYS.find((name) => typeof record[name] === "string" && (record[name] as string).trim());
    text = key ? record[key] as string : (Object.values(record).find((item) => typeof item === "string" && item.trim()) as string | undefined) ?? "";
  }
  const line = text.replace(/\s+/g, " ").trim();
  return line.length > 120 ? `${line.slice(0, 119)}…` : line;
}

// The row title of an approval: the tool and what it acts on, for example "bash: npm test".
export function approvalTitle(approval: Approval, t: Translate): string {
  const tool = approval.tool || t("Command", "コマンド");
  const target = approvalTarget(approval.args);
  return target ? `${tool}: ${target}` : tool;
}

function waitingItems(data: NextHomeData, t: Translate): Waiting[] {
  const approvals = data.approvals.filter((approval) => approval.status === "pending")
    .map((approval): Waiting => ({ key: `a:${approval.id}`, kind: "approval", session: approval.session, label: approvalTitle(approval, t), at: approval.requested_at }));
  const questions = (data.questions ?? []).filter((question) => !question.status || question.status === "pending")
    .map((question): Waiting => ({ key: `q:${question.id}`, kind: "question", session: question.session, label: t(`Question: ${question.questions[0]?.question ?? ""}`, `質問：${question.questions[0]?.question ?? ""}`), at: question.created_at }));
  return [...approvals, ...questions].sort((a, b) => ms(a.at) - ms(b.at));
}

function approvalsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate, view?: string): WidgetView {
  if (!data.connected) return { state: "unavailable", message: t("Not connected to the server. The waiting list is shown again when it connects.", "サーバーにつながっていません。つながると待ちの一覧をもう一度出します。") };
  if (data.loading) return { state: "loading" };
  const waiting = waitingItems(data, t);
  const answer = String(waiting.length);
  const answerLabel = t(`${waiting.length} waiting`, `${waiting.length} 件の判断待ち`);
  if (!waiting.length) return { state: "empty", answer, answerLabel, light: true, message: t("Nothing is waiting for your decision.", "判断を待っているものはありません。") };
  // Waiting on the user is the one thing the Home must not let slip by: the count takes the needs colour.
  const head = { answer, answerLabel, answerTone: "needs" as const };
  if (view === "ages") return approvalAges(data, waiting, size, actions, t, head);
  const shown = waiting.slice(0, rowsFor(size, 1, 10, 10));
  return {
    state: "ready", ...head, light: waiting.length <= 1,
    action: actions.openAllApprovals ? { label: t("All", "すべて"), onClick: actions.openAllApprovals } : undefined,
    children: <FitList t={t} total={waiting.length} items={shown.map((item) => {
      const title = sessionTitle(data, item.session, t("Untitled section", "無題のセクション"));
      const age = decisionAgeLabel(item.at, data.now, t);
      const kind = item.kind === "question" ? t("Question", "質問") : t("Approval", "承認");
      return { key: item.key, node: <button type="button" className="nh-row" title={item.label} onClick={() => actions.openSession(item.session)}>
        <span className="nh-needs-mark" aria-hidden="true" />
        <span className="nh-row-main"><strong><span className="sr-only">{kind}: </span>{item.label}</strong>{size !== "small" && <small>{title}</small>}</span>
        {size !== "small" && age && <span className="nh-row-meta">{age}</span>}
      </button> };
    })} />,
  };
}

/** Wait time per decision, oldest first, on a square-root scale so 5 minutes and 2 hours both read. */
function approvalAges(data: NextHomeData, waiting: Waiting[], size: WidgetSize, actions: NextHomeActions, t: Translate, head: Pick<WidgetView, "answer" | "answerLabel" | "answerTone">): WidgetView {
  const action = actions.openAllApprovals ? { label: t("All", "すべて"), onClick: actions.openAllApprovals } : undefined;
  const minutes = (item: Waiting) => Math.max(0, (data.now - ms(item.at)) / 60000);
  if (size === "small") return { state: "ready", ...head, action, children: <p className="nh-chart-line">{t("Oldest", "一番古い")}: <strong>{elapsed(waiting[0].at || data.now, data.now, t)}</strong></p> };
  const top = Math.max(120, minutes(waiting[0]));
  const rows = waiting.slice(0, rowsFor(size, 1, 5, 10)).map((item) => ({
    key: item.key,
    label: item.label,
    sub: sessionTitle(data, item.session, t("Untitled section", "無題のセクション")),
    display: item.at ? elapsed(item.at, data.now, t) : t("unknown", "不明"),
    segments: item.at ? [{ value: minutes(item), tone: "needs" as Tone }] : [],
    onClick: () => actions.openSession(item.session),
  }));
  return {
    state: "ready", ...head, action,
    children: <HBars rows={rows} label={t("How long each decision has waited", "それぞれの判断の待ち時間")} max={top} scale={(value) => Math.sqrt(value / top)}
      ticks={[{ at: 5, label: t("5m", "5分") }, { at: 30, label: t("30m", "30分") }, { at: 120, label: t("2h", "2時間") }]} />,
  };
}

function runningView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  if (data.runState === "failed") return { state: "failed", message: t("Runs could not be read.", "実行の一覧を読めませんでした。"), retry: actions.refresh };
  if (data.loading || data.runState === "loading") return { state: "loading" };
  const running = data.runs.filter((run) => RUNNING.has(run.Status));
  const waiting = data.runs.filter((run) => WAITING.has(run.Status));
  const answer = t(`${running.length} running, ${waiting.length} queued`, `実行中 ${running.length}、待ち ${waiting.length}`);
  const newSection = { label: t("New section", "新しいセクション"), onClick: actions.newSection };
  if (!running.length && !waiting.length) return { state: "empty", answer, action: newSection, light: true, message: t("Nothing is running.", "動いている実行はありません。") };
  const all = [...running, ...waiting].sort((a, b) => ms(b.UpdatedAt) - ms(a.UpdatedAt));
  return {
    state: "ready", answer, action: newSection, light: all.length <= 1,
    children: size === "small" ? null : <FitList t={t} total={all.length} items={all.slice(0, 10).map((run) => {
      const title = run.Prompt?.trim() || sessionTitle(data, run.SessionID, t("Untitled task", "無題のタスク"));
      const state = RUNNING.has(run.Status) ? "running" : "queued";
      return { key: run.ID, className: "nh-row-with-action", node: <>
        <button type="button" className="nh-row" data-state={state} title={title} onClick={() => actions.openSession(run.SessionID)}>
          <span className="nh-row-main"><strong>{title}</strong><small>{state === "running" ? t("Running", "実行中") : t("Queued", "待ち")}</small></span>
          <span className="nh-row-meta">{elapsed(run.CreatedAt || run.UpdatedAt, data.now, t)}</span>
        </button>
        {actions.stopRun && state === "running" && <button type="button" className="secondary nh-row-action" aria-label={t(`Stop ${title}`, `${title}を止める`)} onClick={() => actions.stopRun?.(run)}>{t("Stop", "止める")}</button>}
      </> };
    })} />,
  };
}

function resultsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate, view?: string): WidgetView {
  if (data.runState === "failed") return { state: "failed", message: t("Runs could not be read.", "実行の一覧を読めませんでした。"), retry: actions.refresh };
  if (data.loading || data.runState === "loading") return { state: "loading" };
  const ended = data.runs.filter((run) => DONE.has(run.Status) || FAILED.has(run.Status) || STOPPED.has(run.Status)).sort((a, b) => ms(b.EndedAt || b.UpdatedAt) - ms(a.EndedAt || a.UpdatedAt));
  const today = ended.filter((run) => data.now - ms(run.EndedAt || run.UpdatedAt) < DAY);
  const count = (set: Set<string>) => today.filter((run) => set.has(run.Status)).length;
  const answer = t(`${count(DONE)} done, ${count(FAILED)} failed`, `完了 ${count(DONE)}、失敗 ${count(FAILED)}`);
  const answerLabel = t(`In the last 24 hours: ${count(DONE)} done, ${count(FAILED)} failed, ${count(STOPPED)} stopped`, `24 時間で 完了 ${count(DONE)}、失敗 ${count(FAILED)}、止めた ${count(STOPPED)}`);
  if (!ended.length) return { state: "empty", answer, answerLabel, message: t("No run has finished yet.", "まだ終わった実行はありません。") };
  if (view === "share") return resultShare(data, ended, today, size, actions, t, { answer, answerLabel });
  const label = (run: Run) => DONE.has(run.Status) ? t("Done", "完了") : FAILED.has(run.Status) ? t("Failed", "失敗") : t("Stopped", "止めた");
  return {
    state: "ready", answer, answerLabel,
    children: size === "small" ? null : <FitList t={t} total={ended.length} items={ended.slice(0, 10).map((run) => {
      const title = run.Prompt?.trim() || sessionTitle(data, run.SessionID, t("Untitled task", "無題のタスク"));
      return { key: run.ID, node: <button type="button" className="nh-row" title={title} data-result={DONE.has(run.Status) ? "done" : FAILED.has(run.Status) ? "failed" : "stopped"} onClick={() => actions.openSession(run.SessionID)}>
        <span className="nh-row-main"><strong>{title}</strong><small>{label(run)}{size === "large" && FAILED.has(run.Status) && run.Error ? `: ${run.Error}` : ""}</small></span>
        <span className="nh-row-meta">{new Date(ms(run.EndedAt || run.UpdatedAt)).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })}</span>
      </button> };
    })} />,
  };
}

const RESULT_TONES: Tone[] = ["done", "failed", "stopped"];

function resultParts(runs: Run[], t: Translate) {
  return [
    { key: "done", label: t("Done", "完了"), value: runs.filter((run) => DONE.has(run.Status)).length, tone: "done" as Tone },
    { key: "failed", label: t("Failed", "失敗"), value: runs.filter((run) => FAILED.has(run.Status)).length, tone: "failed" as Tone },
    { key: "stopped", label: t("Stopped", "止めた"), value: runs.filter((run) => STOPPED.has(run.Status)).length, tone: "stopped" as Tone },
  ];
}

function localDay(time: number) {
  const date = new Date(time);
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

/** Done / failed / stopped as a share of the last 24 hours, by project, and over 7 days. */
function resultShare(data: NextHomeData, ended: Run[], today: Run[], size: WidgetSize, actions: NextHomeActions, t: Translate, head: Pick<WidgetView, "answer" | "answerLabel">): WidgetView {
  const share = <ShareBar parts={resultParts(today, t)} label={t("Results in the last 24 hours", "24 時間の結果の割合")} />;
  const partial = data.runs.length >= 100 ? t("Only the latest 100 runs are counted.", "直近 100 件の実行だけを数えています。") : undefined;
  if (size === "small") return { state: "ready", ...head, children: share };
  if (size === "medium") {
    const groups = new Map<string, Run[]>();
    for (const run of today) groups.set(projectKey(run.CWD || ""), [...(groups.get(projectKey(run.CWD || "")) ?? []), run]);
    const rows = [...groups.entries()].sort((a, b) => b[1].length - a[1].length).slice(0, 4).map(([key, runs]) => {
      const project = data.projects.find((item) => projectKey(item.path) === key);
      const parts = resultParts(runs, t);
      const failed = parts[1].value;
      return {
        key: key || "none",
        label: project?.name || (runs[0].CWD ? folderName(runs[0].CWD) : t("No folder", "フォルダなし")),
        display: failed ? t(`${failed} failed`, `失敗 ${failed}`) : t(`${runs.length} runs`, `${runs.length} 件`),
        segments: parts.map((part) => ({ value: part.value, tone: part.tone })),
        onClick: project && actions.openProject ? () => actions.openProject?.(project.path) : undefined,
      };
    });
    return { state: "ready", ...head, partial, children: <div className="nh-chart-stack">{share}{rows.length > 0 && <HBars rows={rows} label={t("Results by project, last 24 hours", "プロジェクトごとの結果（24 時間）")} />}</div> };
  }
  const days = Array.from({ length: 7 }, (_, index) => localDay(data.now - (6 - index) * DAY));
  const columns = days.map((day) => {
    const runs = ended.filter((run) => localDay(ms(run.EndedAt || run.UpdatedAt)) === day);
    return { label: day.slice(5).replace("-", "/"), values: resultParts(runs, t).map((part) => part.value) };
  });
  return { state: "ready", ...head, partial, children: <div className="nh-chart-stack">{share}<Bars columns={columns} tones={RESULT_TONES} names={resultParts([], t).map((part) => part.label)} label={t("Results per day, last 7 days", "1 日ごとの結果（7 日）")} /></div> };
}

function ago(stamp: number, now: number, t: Translate) {
  const minutes = Math.max(0, Math.floor((now - ms(stamp)) / 60000));
  if (minutes < 1) return t("just now", "たった今");
  if (minutes < 60) return t(`${minutes} min ago`, `${minutes} 分前`);
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t(`${hours} h ago`, `${hours} 時間前`);
  const days = Math.floor(hours / 24);
  return t(`${days} d ago`, `${days} 日前`);
}

function folderName(path: string) {
  return path.replace(/[\\/]+$/, "").split(/[\\/]/).at(-1) || path;
}

function sessionFolder(data: NextHomeData, session: Session) {
  return data.sessionProjects?.[session.id] || session.cwd || "";
}

function projectName(data: NextHomeData, path: string) {
  if (!path) return "";
  const key = projectKey(path);
  return data.projects.find((project) => projectKey(project.path) === key)?.name || folderName(path);
}

function resumeView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  if (data.loading) return { state: "loading" };
  const newSection = { label: t("New section", "新しいセクション"), onClick: actions.newSection };
  const recent = data.sessions.filter((session) => !session.archived).sort((a, b) => ms(b.updated_at) - ms(a.updated_at));
  if (!recent.length) return { state: "empty", action: newSection, message: t("No conversation yet.", "まだ会話がありません。") };
  const latest = recent[0];
  const untitled = t("Untitled section", "無題のセクション");
  const rowButton = (session: Session, showProject: boolean) => <button type="button" className="nh-row" title={session.title?.trim() || untitled} onClick={() => actions.openSession(session.id)}>
    <span className="nh-row-main"><strong>{session.title?.trim() || untitled}</strong>{showProject && sessionFolder(data, session) && <small>{projectName(data, sessionFolder(data, session))}</small>}</span>
    <span className="nh-row-meta">{ago(session.updated_at, data.now, t)}</span>
  </button>;
  const row = (session: Session, showProject: boolean) => <li key={session.id}>{rowButton(session, showProject)}</li>;
  const when = ago(latest.updated_at, data.now, t);
  const latestTitle = latest.title?.trim() || untitled;
  const answer = when;
  const answerLabel = t(`Last conversation ${when}`, `最後の会話は ${when}`);
  // A small tile answers "where was I": the last conversation's name, with how long ago after it.
  if (size === "small") return { state: "ready", answer: latestTitle, answerNote: when, answerLabel: t(`Last conversation: ${latestTitle}, ${when}`, `最後の会話：${latestTitle}（${when}）`), children: null };
  if (size === "medium") return { state: "ready", answer, answerLabel, action: newSection, children: <FitList t={t} total={recent.length} items={recent.slice(0, 10).map((session) => ({ key: session.id, node: rowButton(session, true) }))} /> };
  const groups = new Map<string, Session[]>();
  for (const session of recent.slice(0, 10)) {
    const key = projectKey(sessionFolder(data, session));
    groups.set(key, [...(groups.get(key) || []), session]);
  }
  return {
    state: "ready", answer, answerLabel, action: newSection,
    children: <div className="nh-groups">{[...groups].map(([key, sessions]) => <section key={key || "none"} aria-label={key ? projectName(data, sessionFolder(data, sessions[0])) : t("No project", "プロジェクトなし")}>
      <h3>{key ? projectName(data, sessionFolder(data, sessions[0])) : t("No project", "プロジェクトなし")}</h3>
      <ul className="nh-rows">{sessions.map((session) => row(session, false))}</ul>
    </section>)}</div>,
  };
}

type ProjectLine = { path: string; name: string; conversations: number; attention: boolean; changes?: number; git?: GitSummary; updated: number };

function projectLines(data: NextHomeData): ProjectLine[] {
  const failedSince = data.now - DAY;
  const waitingSessions = new Set(data.approvals.filter((approval) => approval.status === "pending").map((approval) => approval.session));
  return uniqueByFolder(data.projects).map((project) => {
    const key = projectKey(project.path);
    const sessions = data.sessions.filter((session) => !session.archived && projectKey(sessionFolder(data, session)) === key);
    const ids = new Set(sessions.map((session) => session.id));
    const failed = data.runs.some((run) => FAILED.has(run.Status) && ms(run.EndedAt || run.UpdatedAt) >= failedSince && (ids.has(run.SessionID) || (run.CWD && projectKey(run.CWD) === key)));
    const git = data.git?.[key];
    return {
      path: project.path, name: project.name || folderName(project.path),
      conversations: sessions.length,
      attention: failed || sessions.some((session) => waitingSessions.has(session.id)),
      changes: git?.state === "ready" ? git.files.length : undefined, git,
      updated: Math.max(ms(project.last_used), ...sessions.map((session) => ms(session.updated_at)), 0),
    };
  }).sort((a, b) => Number(b.attention) - Number(a.attention) || b.updated - a.updated);
}

function changesText(line: ProjectLine, t: Translate) {
  if (line.changes !== undefined) return t(`${line.changes} changed`, `変更 ${line.changes}`);
  return t("changes —", "変更 —");
}

/** "1 needs attention", "2 need attention". */
export function attentionText(count: number, t: Translate): string {
  return t(`${count} ${count === 1 ? "needs" : "need"} attention`, `注意 ${count}`);
}

function projectsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  if (data.loading) return { state: "loading" };
  const add = actions.addProject ? { label: t("Add project", "プロジェクトを追加"), onClick: actions.addProject } : undefined;
  const lines = projectLines(data);
  if (!lines.length) return { state: "empty", action: add, message: t("No projects.", "プロジェクトがありません。") };
  const attention = lines.filter((line) => line.attention).length;
  const answer = String(lines.length);
  const answerLabel = t(`${lines.length} ${lines.length === 1 ? "project" : "projects"}, ${attentionText(attention, t)}`, `プロジェクト ${lines.length}、注意 ${attention}`);
  const open = (path: string) => actions.openProject?.(path);
  const mark = (line: ProjectLine) => line.attention ? <span className="nh-flag">{t("Needs attention", "注意")}</span> : null;
  if (size === "small") return { state: "ready", answer, answerLabel, action: add, light: true, children: attention ? <p className="nh-note"><span className="nh-flag">{attentionText(attention, t)}</span></p> : null };
  if (size === "medium") return {
    state: "ready", answer, answerLabel, action: add, light: lines.length <= 1,
    children: <FitList t={t} total={lines.length} items={lines.slice(0, 10).map((line) => ({ key: line.path, node: <button type="button" className="nh-row" title={line.name} onClick={() => open(line.path)}>
      <span className="nh-row-main"><strong>{line.name}</strong><small>{t(`${line.conversations} ${line.conversations === 1 ? "conversation" : "conversations"}`, `会話 ${line.conversations}`)}, {changesText(line, t)}</small></span>
      {mark(line)}
    </button> }))} />,
  };
  return {
    state: "ready", answer, answerLabel, action: add,
    partial: t("CI is not shown yet.", "CI はまだ出していません。"),
    children: <table className="nh-table">
      <thead><tr><th scope="col">{t("Project", "プロジェクト")}</th><th scope="col">{t("Conversations", "会話")}</th><th scope="col">{t("Changes", "変更")}</th><th scope="col">{t("Updated", "最終更新")}</th></tr></thead>
      <tbody>{lines.slice(0, 10).map((line) => <tr key={line.path}>
        <th scope="row"><button type="button" className="nh-link" onClick={() => open(line.path)}>{line.name}</button>{mark(line)}</th>
        <td>{line.conversations}</td>
        <td>{line.changes ?? "—"}</td>
        <td>{line.updated ? ago(line.updated, data.now, t) : "—"}</td>
      </tr>)}</tbody>
    </table>,
  };
}

/**
 * The folder the Changes widget looks at: the one the user chose while it still is a project;
 * else the only project; else the project of the most recent conversation. Empty when none can be told.
 */
export function changesProjectFor(chosen: string, projects: readonly Project[], sessions: readonly Session[], sessionProjects?: Record<string, string>): string {
  const choices = uniqueByFolder(projects);
  if (chosen && choices.some((project) => projectKey(project.path) === projectKey(chosen))) return chosen;
  if (choices.length === 1) return choices[0].path;
  const recent = sessions.filter((session) => !session.archived).sort((a, b) => ms(b.updated_at) - ms(a.updated_at));
  for (const session of recent) {
    const folder = sessionProjects?.[session.id] || session.cwd || "";
    const project = folder && choices.find((item) => projectKey(item.path) === projectKey(folder));
    if (project) return project.path;
  }
  return "";
}

function projectChooser(data: NextHomeData, actions: NextHomeActions, t: Translate, current: string) {
  const choices = uniqueByFolder(data.projects);
  // With one project there is nothing to choose.
  if (!actions.chooseChangesProject || choices.length < (current ? 2 : 1)) return null;
  return <label className="nh-chooser">
    <span>{t("Project", "プロジェクト")}</span>
    <select value={current} onChange={(event) => actions.chooseChangesProject?.(event.target.value)}>
      {!current && <option value="">{t("Choose…", "選ぶ…")}</option>}
      {choices.map((project) => <option key={project.path} value={project.path}>{project.name || folderName(project.path)}</option>)}
    </select>
  </label>;
}

function changesView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate, view?: string): WidgetView {
  if (data.loading) return { state: "loading" };
  const chosen = data.changesProject && data.projects.find((project) => projectKey(project.path) === projectKey(data.changesProject || ""));
  if (!chosen) {
    if (!data.projects.length) return { state: "empty", message: t("Add a project to see its changes.", "プロジェクトを足すと、その変更が見られます。") };
    return {
      state: "ready", answer: t("Choose a project", "プロジェクトを選ぶ"), answerTone: "muted", answerLabel: t("No project chosen", "プロジェクト未設定"), light: true,
      children: <div className="nh-setup"><p>{t("Choose which project's changes to show.", "どのプロジェクトの変更を見るか選んでください。")}</p>{projectChooser(data, actions, t, "")}</div>,
    };
  }
  const summary = data.git?.[projectKey(chosen.path)];
  const open = actions.openProject ? { label: t("Open in work pane", "作業ペインで開く"), onClick: () => actions.openProject?.(chosen.path) } : undefined;
  const chooser = size === "small" ? null : projectChooser(data, actions, t, chosen.path);
  if (!summary || summary.state === "loading") return { state: "loading" };
  if (summary.state === "not-git") return { state: "unavailable", answer: "—", answerLabel: t("Not a Git folder", "Git のフォルダではありません"), message: t(`${chosen.name || folderName(chosen.path)} is not a Git folder.`, `${chosen.name || folderName(chosen.path)} は Git のフォルダではありません。`) };
  if (summary.state === "failed") return { state: "failed", message: t("Changes could not be read.", "変更を読めませんでした。"), retry: actions.refresh };
  const count = summary.files.length;
  const answer = t(`${count} files`, `${count} ファイル`);
  const answerLabel = t(`${count} uncommitted files in ${chosen.name || folderName(chosen.path)}`, `${chosen.name || folderName(chosen.path)} のコミット前の変更 ${count} ファイル`);
  if (!count) return { state: "ready", answer, answerLabel, action: open, light: true, children: <>{chooser}<p className="nh-note">{t("No uncommitted changes.", "コミットしていない変更はありません。")}</p></> };
  if (view === "lines" && summary.state === "ready" && summary.lines) return changeLines(summary.files.map((file) => file.Path), summary.lines.stats, summary.lines.truncated, size, chosen.path, actions, t, { answer, answerLabel, action: open }, chooser);
  const linesMissing = view === "lines" ? t("Line counts could not be read; showing the list.", "行数を読めなかったので一覧で出しています。") : undefined;
  if (size === "small") return { state: "ready", answer, answerLabel, action: open, partial: linesMissing, children: null };
  const shown = summary.files.slice(0, size === "medium" ? 6 : 14);
  return {
    state: "ready", answer, answerLabel, action: open,
    partial: linesMissing ?? (size === "large" ? t("Line counts are in the Lines view.", "行数は「行数」の見せ方で出します。") : undefined),
    children: <>{chooser}<ul className="nh-rows nh-files">{shown.map((file) => <li key={file.Path}>
      <button type="button" className="nh-row" title={file.Path} onClick={() => actions.openProject?.(chosen.path)}>
        <span className="nh-mark" aria-hidden="true">{changeMark(file)}</span>
        <span className="nh-row-main"><strong>{middlePath(file.Path, size === "medium" ? 36 : 64)}</strong></span>
      </button>
    </li>)}</ul>{count > shown.length && <p className="nh-note">{t(`${count - shown.length} more`, `ほか ${count - shown.length} 件`)}</p>}</>,
  };
}

/** Added and deleted lines: one two-colour band when small, per-file bars otherwise. Files Git cannot count are not drawn as zero. */
function changeLines(paths: string[], stats: GitLineStat[], truncated: boolean, size: WidgetSize, folder: string, actions: NextHomeActions, t: Translate, head: Pick<WidgetView, "answer" | "answerLabel" | "action">, chooser: ReturnType<typeof projectChooser>): WidgetView {
  const byPath = new Map(stats.map((stat) => [stat.Path, stat]));
  const counted = (stat: GitLineStat | undefined): stat is GitLineStat & { Added: number; Deleted: number } => !!stat && stat.Added !== null && stat.Deleted !== null;
  const known = paths.map((path) => byPath.get(path)).filter(counted);
  const unknown = paths.length - known.length;
  const added = known.reduce((sum, stat) => sum + stat.Added, 0);
  const deleted = known.reduce((sum, stat) => sum + stat.Deleted, 0);
  const partial = [truncated ? t("Some files were not counted.", "一部のファイルは数えていません。") : "", unknown ? t(`${unknown} files cannot be counted (binary or new).`, `数えられないファイル ${unknown}（バイナリか新しいファイル）。`) : ""].filter(Boolean).join(" ") || undefined;
  const band = <ShareBar parts={[{ key: "added", label: t("Added", "追加"), value: added, tone: "added" }, { key: "deleted", label: t("Deleted", "削除"), value: deleted, tone: "deleted" }]} label={t("Lines added and deleted", "追加と削除の行数")} />;
  if (size === "small") return { state: "ready", ...head, partial, children: band };
  const rows = paths.map((path) => ({ path, stat: byPath.get(path) }))
    .sort((a, b) => (counted(b.stat) ? b.stat.Added + b.stat.Deleted : -1) - (counted(a.stat) ? a.stat.Added + a.stat.Deleted : -1))
    .slice(0, size === "medium" ? 6 : 12)
    .map(({ path, stat }) => ({
      key: path,
      label: middlePath(path, size === "medium" ? 28 : 48),
      display: counted(stat) ? `+${stat.Added} −${stat.Deleted}` : "—",
      segments: counted(stat) ? [{ value: stat.Added, tone: "added" as Tone }, { value: stat.Deleted, tone: "deleted" as Tone }] : [],
      onClick: actions.openProject ? () => actions.openProject?.(folder) : undefined,
    }));
  return { state: "ready", ...head, partial, children: <div className="nh-chart-stack">{chooser}{band}<HBars rows={rows} label={t("Lines changed per file", "ファイルごとの増減")} /></div> };
}

function noticeLine(notice: Notice) {
  const first = (notice.payload || "").split(/\r?\n/).find((line) => line.trim())?.trim() || "";
  return first;
}

type NoticeKind = "approval" | "completed" | "failed" | "stopped" | "other";

function noticeKind(notice: Notice): NoticeKind {
  const kind = (notice.category || notice.type || "").toLowerCase();
  if (kind === "approval") return "approval";
  if (["run_completion", "completed", "run.completed", "task.completed"].includes(kind)) return "completed";
  if (["run_failure", "failed", "error"].includes(kind)) return "failed";
  if (["run_cancellation", "cancelled", "canceled"].includes(kind)) return "stopped";
  return "other";
}

/** The kind of a notice in work words, for the kind filter. */
function noticeKindLabel(kind: NoticeKind, t: Translate) {
  switch (kind) {
    case "approval": return t("Approval requested", "承認待ち");
    case "completed": return t("Run completed", "完了");
    case "failed": return t("Run failed", "失敗");
    case "stopped": return t("Run stopped", "止めた");
    default: return t("Other", "その他");
  }
}

/**
 * The two lines of a notification row: the title leads with what happened (for an approval, the tool),
 * and the second line names the conversation, so the two lines never say the same thing.
 */
export function noticeLines(notice: Notice, sessionName: string, t: Translate): { title: string; sub: string } {
  const kind = noticeKind(notice);
  const first = noticeLine(notice);
  if (kind === "approval") {
    const tool = first.replace(/^approval requested:?\s*/i, "").trim();
    return { title: tool ? t(`Approval requested: ${tool}`, `承認待ち：${tool}`) : noticeKindLabel(kind, t), sub: sessionName };
  }
  if (kind === "failed") return { title: noticeKindLabel(kind, t), sub: [sessionName, first].filter(Boolean).join(" · ") };
  if (kind === "other") return first ? { title: first, sub: sessionName } : { title: t("Notification", "通知"), sub: sessionName };
  return { title: noticeKindLabel(kind, t), sub: sessionName };
}

function shortStamp(stamp: number, now: number) {
  const date = new Date(ms(stamp));
  return now - ms(stamp) < DAY ? date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" }) : date.toLocaleDateString(undefined, { month: "numeric", day: "numeric" });
}

function NoticeRows({ notices, sessionName, limit, now, open, filterable, t }: { notices: Notice[]; sessionName: (id: string) => string; limit: number; now: number; open?: (notice: Notice) => void; filterable: boolean; t: Translate }) {
  const [kind, setKind] = useState("");
  const kinds = [...new Set(notices.map(noticeKind))];
  const matching = notices.filter((notice) => !kind || noticeKind(notice) === kind);
  const list = <FitList t={t} total={matching.length} items={matching.slice(0, limit).map((notice) => {
    const lines = noticeLines(notice, notice.session ? sessionName(notice.session) : "", t);
    return { key: String(notice.id), node: <button type="button" className="nh-row" title={lines.title} data-unread={!notice.read_at || undefined} disabled={!open} onClick={() => open?.(notice)}>
      <span className="nh-row-main"><strong>{lines.title}{!notice.read_at && <span className="sr-only">{t(", unread", "、未読")}</span>}</strong>{lines.sub && <small>{lines.sub}</small>}</span>
      <span className="nh-row-meta">{shortStamp(notice.created_at, now)}</span>
    </button> };
  })} />;
  if (!(filterable && kinds.length > 1)) return list;
  return <div className="nh-chart-stack">
    <label className="nh-chooser"><span>{t("Kind", "種類")}</span>
      <select value={kind} onChange={(event) => setKind(event.target.value)}>
        <option value="">{t("All", "すべて")}</option>
        {kinds.map((value) => <option key={value} value={value}>{noticeKindLabel(value, t)}</option>)}
      </select></label>
    {list}
  </div>;
}

function notificationsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  if (data.loading) return { state: "loading" };
  const sorted = [...data.notices].sort((a, b) => Number(!!a.read_at) - Number(!!b.read_at) || ms(b.created_at) - ms(a.created_at));
  const unread = sorted.filter((notice) => !notice.read_at).length;
  const answer = String(unread);
  const answerLabel = t(`${unread} unread`, `未読 ${unread}`);
  const readAll = unread && actions.readAllNotices ? { label: t("Mark all read", "すべて既読"), onClick: actions.readAllNotices } : undefined;
  if (!sorted.length) return { state: "empty", answer, answerLabel, message: t("No new notifications.", "新しい通知はありません。") };
  if (size === "small") return { state: "ready", answer, answerLabel, children: null };
  return { state: "ready", answer, answerLabel, action: readAll, children: <NoticeRows notices={sorted} sessionName={(id) => sessionTitle(data, id, "")} limit={10} now={data.now} open={actions.openNotice} filterable={size === "large"} t={t} /> };
}

function openGithub(url: string) {
  const safe = externalGithubURL(url);
  if (safe) window.open(safe, "_blank", "noopener,noreferrer");
}

function latestRunFor(pr: GithubPullRequest, runs: GithubRun[]) {
  return runs.filter((run) => run.headBranch === pr.headRefName).sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt))[0];
}

function runLabel(run: GithubRun | undefined, t: Translate) {
  if (!run) return t("No CI", "CI なし");
  const state = githubRunState(run);
  const ja: Record<string, string> = { Queued: "待ち", Running: "実行中", Passed: "成功", Failed: "失敗", Cancelled: "取り消し", Finished: "終了" };
  return t(state.label, ja[state.label] || state.label);
}

function githubView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate, view?: string): WidgetView {
  const summary = data.github;
  const settings = actions.openSettings ? { label: t("Open settings", "設定を開く"), onClick: actions.openSettings } : undefined;
  if (!summary || summary.state === "none") return { state: "unavailable", message: t("Add a project to see its pull requests.", "プロジェクトを足すと、その PR が見られます。") };
  if (summary.state === "loading") return { state: "loading" };
  if (summary.state === "setup") return { state: "unavailable", answer: "—", answerLabel: t("Not connected", "未接続"), action: settings, message: t(`Not connected to GitHub. ${summary.hint}`, `GitHub につながっていません。${githubSetupHintJa(summary.hint)}`) };
  if (summary.state === "failed") return { state: "failed", message: t(`GitHub could not be read: ${summary.message}`, `GitHub を読めませんでした: ${summary.message}`), retry: actions.refresh };
  const latestByWorkflow = new Map<string, GithubRun>();
  for (const run of [...summary.runs].sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt))) {
    const key = `${run.workflowName}@${run.headBranch}`;
    if (!latestByWorkflow.has(key)) latestByWorkflow.set(key, run);
  }
  const failing = [...latestByWorkflow.values()].filter((run) => githubRunState(run).tone === "bad");
  const answer = t(`${summary.prs.length} PRs, ${failing.length} failing`, `PR ${summary.prs.length}、CI 失敗 ${failing.length}`);
  const answerLabel = t(`${summary.prs.length} open pull requests, ${failing.length} failing CI runs in ${summary.repo}`, `${summary.repo} の開いた PR ${summary.prs.length}、失敗した CI ${failing.length}`);
  const open = { label: t("Open on GitHub", "GitHub で開く"), onClick: () => openGithub(`https://github.com/${summary.repo}/pulls`) };
  const partial = [summary.truncated ? t("Partial (latest 50).", "一部だけ（最新 50 件）。") : "", summary.runsFailed ? t("CI runs could not be read.", "CI を読めませんでした。") : "", size !== "small" ? t("Review state is not read yet.", "レビューの状態はまだ読んでいません。") : ""].filter(Boolean).join(" ") || undefined;
  if (view === "signals") return githubSignals(summary.runs, size, t, { answer, answerLabel, action: size === "small" ? undefined : open, partial });
  if (!summary.prs.length && !failing.length) return { state: "empty", answer, answerLabel, action: open, partial, message: t("No open pull request and no failing CI.", "開いた PR も失敗した CI もありません。") };
  if (size === "small") return { state: "ready", answer, answerLabel, partial: summary.truncated ? partial : undefined, children: null };
  const prRows = summary.prs.slice(0, size === "medium" ? 4 : 8).map((pr) => {
    const run = latestRunFor(pr, summary.runs);
    return <li key={`pr-${pr.number}`}>
      <button type="button" className="nh-row" disabled={!externalGithubURL(pr.url)} onClick={() => openGithub(pr.url)}>
        <span className="nh-row-main"><strong>#{pr.number} {pr.title}</strong><small>{pr.isDraft ? t("Draft, ", "下書き、") : ""}{runLabel(run, t)}</small></span>
      </button>
    </li>;
  });
  const failRows = size === "large" ? failing.slice(0, 6).map((run) => <li key={`run-${run.databaseId}`}>
    <button type="button" className="nh-row" data-result="failed" disabled={!externalGithubURL(run.url)} onClick={() => openGithub(run.url)}>
      <span className="nh-row-main"><strong>{run.workflowName}</strong><small>{run.headBranch}: {runLabel(run, t)}</small></span>
    </button>
  </li>) : [];
  return { state: "ready", answer, answerLabel, action: open, partial, children: <ul className="nh-rows">{prRows}{failRows}</ul> };
}

function runTone(run: GithubRun): Tone {
  const state = githubRunState(run);
  if (state.tone === "ok") return "done";
  if (state.tone === "pending") return "running";
  if (state.tone === "bad") return run.conclusion === "cancelled" ? "stopped" : "failed";
  return "unknown";
}

/** The last CI runs as dots, oldest first: all together when small, one row per workflow otherwise. */
function githubSignals(runs: GithubRun[], size: WidgetSize, t: Translate, head: Pick<WidgetView, "answer" | "answerLabel" | "action" | "partial">): WidgetView {
  if (!runs.length) return { state: "empty", ...head, message: t("No CI runs yet.", "CI の記録はまだありません。") };
  const sorted = [...runs].sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
  const dot = (run: GithubRun) => ({ key: String(run.databaseId), tone: runTone(run), label: `${run.workflowName} ${run.headBranch}: ${runLabel(run, t)}, ${new Date(Date.parse(run.createdAt)).toLocaleString()}` });
  if (size === "small") return { state: "ready", ...head, children: <DotStrip dots={sorted.slice(-10).map(dot)} label={t("Last 10 CI runs, oldest first", "直近 10 回の CI（古い順）")} /> };
  const byWorkflow = new Map<string, GithubRun[]>();
  for (const run of sorted) byWorkflow.set(run.workflowName, [...(byWorkflow.get(run.workflowName) ?? []), run]);
  const workflows = [...byWorkflow.entries()].sort((a, b) => Date.parse(b[1].at(-1)!.createdAt) - Date.parse(a[1].at(-1)!.createdAt)).slice(0, size === "medium" ? 4 : 8);
  return {
    state: "ready", ...head,
    children: <ul className="nh-rows nh-signals">{workflows.map(([name, items]) => {
      const last = items.at(-1)!;
      return <li key={name}>
        <button type="button" className="nh-signal-name" disabled={!externalGithubURL(last.url)} onClick={() => openGithub(last.url)}>{name}</button>
        <DotStrip dots={items.slice(-10).map(dot)} label={t(`${name}: last ${Math.min(10, items.length)} runs, oldest first`, `${name}：直近 ${Math.min(10, items.length)} 回（古い順）`)} />
        <span className="nh-row-meta" data-result={runTone(last) === "failed" ? "failed" : undefined}>{runLabel(last, t)}</span>
      </li>;
    })}</ul>,
  };
}

const HOUR = 60 * 60 * 1000;
/** A run still marked running with no update for this long may be stuck. */
export const STUCK_AFTER = 10 * 60 * 1000;

const isStuck = (run: Run, now: number) => RUNNING.has(run.Status) && now - ms(run.UpdatedAt) >= STUCK_AFTER;

function timelineTone(run: Run): Tone | undefined {
  if (RUNNING.has(run.Status)) return "running";
  if (DONE.has(run.Status)) return "done";
  if (FAILED.has(run.Status)) return "failed";
  if (STOPPED.has(run.Status)) return "stopped";
  return undefined;
}

function clock(time: number) {
  return new Date(time).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
}

/** Runs on a time axis, one row per project (most runs first), with the ones that may be stuck marked and named. */
function timelineView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate, view?: string): WidgetView {
  if (data.runState === "failed") return { state: "failed", message: t("Runs could not be read.", "実行の一覧を読めませんでした。"), retry: actions.refresh };
  if (data.loading || data.runState === "loading") return { state: "loading" };
  const hours = view === "24h" ? 24 : 6;
  const from = data.now - hours * HOUR;
  const running = data.runs.filter((run) => RUNNING.has(run.Status));
  const stuck = running.filter((run) => isStuck(run, data.now));
  const answer = t(`${running.length} running, ${stuck.length} may be stuck`, `動いている ${running.length}、止まっていそう ${stuck.length}`);
  const partial = data.runs.length >= 100 ? t("Only the latest 100 runs are shown.", "直近 100 件だけを見ています。") : undefined;
  if (size === "small") return { state: "ready", answer, partial, children: null };
  const end = (run: Run) => RUNNING.has(run.Status) ? data.now : ms(run.EndedAt || run.UpdatedAt);
  const start = (run: Run) => ms(run.CreatedAt || run.UpdatedAt);
  const shown = data.runs.filter((run) => timelineTone(run) && end(run) >= from && start(run) <= data.now);
  if (!shown.length) return { state: "empty", answer, partial, message: t(`No runs in the last ${hours} hours.`, `この ${hours} 時間に実行はありません。`) };
  const groups = new Map<string, Run[]>();
  for (const run of shown) groups.set(projectKey(run.CWD || ""), [...(groups.get(projectKey(run.CWD || "")) ?? []), run]);
  const sorted = [...groups.entries()].sort((a, b) => b[1].length - a[1].length);
  const limit = size === "medium" ? 4 : 8;
  const word: Record<string, [string, string]> = { done: ["done", "済み"], failed: ["failed", "失敗"], running: ["running", "動いている"], stopped: ["stopped", "止めた"] };
  const rows: TimeBandRow[] = sorted.slice(0, limit).map(([key, runs]) => {
    const name = key ? projectName(data, runs[0].CWD) : t("No folder", "フォルダなし");
    const counts = (["done", "failed", "running", "stopped"] as const).map((tone) => [tone, runs.filter((run) => timelineTone(run) === tone).length] as const).filter(([, count]) => count > 0);
    const stuckHere = runs.filter((run) => isStuck(run, data.now)).length;
    const parts = counts.map(([tone, count]) => t(`${count} ${word[tone][0]}`, `${word[tone][1]} ${count}`));
    if (stuckHere) parts.push(t(`${stuckHere} may be stuck`, `止まっていそう ${stuckHere}`));
    return {
      key: key || "none",
      label: name,
      spoken: t(`${name}: ${parts.join(", ")}`, `${name}：${parts.join("、")}`),
      note: stuckHere ? (stuckHere > 1 ? t(`${stuckHere} may be stuck`, `止まっていそう ${stuckHere}`) : t("May be stuck", "止まっていそう")) : undefined,
      bands: [...runs].sort((a, b) => start(a) - start(b)).map((run) => {
        const tone = timelineTone(run)!;
        const title = run.Prompt?.trim() || sessionTitle(data, run.SessionID, t("Untitled task", "無題のタスク"));
        const state = isStuck(run, data.now) ? t(`may be stuck, no update for ${elapsed(run.UpdatedAt, data.now, t)}`, `止まっていそう（${elapsed(run.UpdatedAt, data.now, t)}更新なし）`) : t(word[tone][0], word[tone][1]);
        const span = RUNNING.has(run.Status) ? t(`${clock(start(run))} to now`, `${clock(start(run))}〜今`) : `${clock(start(run))}–${clock(end(run))}`;
        return { key: run.ID, start: start(run), end: end(run), tone, stuck: isStuck(run, data.now), quiet: isStuck(run, data.now) ? ms(run.UpdatedAt) : undefined, label: `${title}: ${state}, ${span}` };
      }),
    };
  });
  const rest = sorted.length - rows.length;
  // Room on the right so the now line is not lost on the edge.
  const to = data.now + hours * HOUR * 0.04;
  // Ticks on whole local hours: every 2 hours over 6 hours, every 6 over 24; none right next to the now line.
  const every = hours === 6 ? 2 : 6;
  const first = new Date(from);
  first.setMinutes(0, 0, 0);
  while (first.getTime() < from || first.getHours() % every) first.setHours(first.getHours() + 1);
  const ticks: { at: number; label: string }[] = [];
  for (let tick = first.getTime(); tick < data.now - hours * HOUR * 0.08; tick += every * HOUR) ticks.push({ at: tick, label: clock(tick) });
  return {
    state: "ready", answer, partial,
    children: <div className="nh-chart-stack">
      <TimeBands rows={rows} from={from} to={to} now={data.now} ticks={ticks} nowLabel={t("now", "今")} label={t(`Runs by project, last ${hours} hours`, `プロジェクトごとの実行（${hours} 時間）`)} />
      {rest > 0 && <p className="nh-note">{t(rest === 1 ? "1 more project" : `${rest} more projects`, `ほか ${rest}`)}</p>}
    </div>,
  };
}

function NotesBody({ notes, size, t }: { notes: LocalNotes; size: WidgetSize; t: Translate }) {
  const [label, setLabel] = useState("");
  const open = notes.todos.filter((item) => !item.done);
  const done = notes.todos.filter((item) => item.done);
  const shown = [...open, ...done].slice(0, size === "medium" ? 5 : 8);
  return <div className="nh-notes">
    <form className="nh-notes-add" onSubmit={(event) => { event.preventDefault(); notes.add(label); setLabel(""); }}>
      <input aria-label={t("New to-do", "新しい To-do")} placeholder={notes.todos.length ? t("Add a to-do", "To-do を足す") : t("Write one thing to do", "やることを 1 つ書いてみましょう")} value={label} maxLength={300} disabled={notes.readFailed} onChange={(event) => setLabel(event.target.value)} />
      <button type="submit" className="secondary" disabled={notes.readFailed || !label.trim()}>{t("Add", "足す")}</button>
    </form>
    {shown.length > 0 && <ul className="nh-rows nh-todos">{shown.map((item) => <li key={item.id} data-done={item.done || undefined}>
      <label><input type="checkbox" checked={item.done} disabled={notes.readFailed} onChange={() => notes.toggle(item.id)} /><span>{item.label}</span></label>
    </li>)}</ul>}
    {size === "large" && <label className="nh-note-text"><span>{t("Note", "メモ")}</span>
      <textarea value={notes.note} disabled={notes.readFailed} placeholder={t("Anything to remember", "覚えておくこと")} onChange={(event) => notes.setNote(event.target.value)} /></label>}
    {(notes.readFailed || notes.saveFailed) && <p className="nh-note" role="status">{notes.readFailed ? t("Saved notes could not be read.", "保存したメモを読めませんでした。") : t("Not saved. Your text stays here.", "保存できませんでした。入力はここに残っています。")}</p>}
  </div>;
}

function notesView(data: NextHomeData, size: WidgetSize, _actions: NextHomeActions, t: Translate): WidgetView {
  const notes = data.notes;
  if (!notes) return { state: "unavailable", message: t("Notes are not available here.", "ここではメモを使えません。") };
  const left = notes.todos.filter((item) => !item.done).length;
  const answer = String(left);
  const answerLabel = t(`${left} to-dos left`, `残りの To-do ${left}`);
  if (size === "small") return { state: "ready", answer, answerLabel, children: null };
  return { state: "ready", answer, answerLabel, children: <NotesBody notes={notes} size={size} t={t} /> };
}

/** Widgets not built yet (H7) show their name and say so; only reachable through the developer switch. */
function notYetView(t: Translate): WidgetView {
  return { state: "unavailable", answer: "—", answerLabel: t("unknown", "分からない"), message: t("This widget comes in a later step of the Home rebuild.", "このウィジェットは Home の作り直しの後の段で入ります。") };
}

export function widgetView(id: WidgetKindId, size: WidgetSize, data: NextHomeData, actions: NextHomeActions, t: Translate, view?: string): WidgetView {
  switch (id) {
    case "approvals": return approvalsView(data, size, actions, t, view);
    case "running": return runningView(data, size, actions, t);
    case "results": return resultsView(data, size, actions, t, view);
    case "resume": return resumeView(data, size, actions, t);
    case "projects": return projectsView(data, size, actions, t);
    case "changes": return changesView(data, size, actions, t, view);
    case "notifications": return notificationsView(data, size, actions, t);
    case "github": return githubView(data, size, actions, t, view);
    case "notes": return notesView(data, size, actions, t);
    case "timeline": return timelineView(data, size, actions, t, view);
    default: return addableView(id, size, data, actions, t, view) ?? notYetView(t);
  }
}
