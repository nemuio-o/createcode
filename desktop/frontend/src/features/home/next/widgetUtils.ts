import type { Approval, Project, Run, Session } from "../../../api";
import { isTemporaryWorkspace } from "../../app/threadTitle";
import { isPending, type WaitingKind } from "../../app/waiting";
import { resolveSessionProject } from "../../conversation/projectLabel";
import { runStatusLabel } from "../../conversation/stateWords";
import type { Tone } from "./charts";
import { readFeed, type Feed } from "./feeds";
import { projectKey, uniqueByFolder } from "./gitSummary";
import type { Cells } from "./gridLayout";
import type { FeedContext, NextHomeData, Translate } from "./widgetTypes";

// Run status groups.
export const RUNNING = new Set(["running"]);
export const WAITING = new Set(["pending", "queued"]);
export const FAILED = new Set(["failed"]);
/** The run stopped before its result was saved: neither done nor failed until someone looks. */
export const UNCLEAR = new Set(["interrupted_unknown"]);
export const STOPPED = new Set(["cancelled"]);
export const DONE = new Set(["completed"]);
export const ENDED = new Set([...FAILED, ...UNCLEAR, ...STOPPED, ...DONE]);

export const MINUTE = 60 * 1000;
export const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;
/** A running run without an update for this long is "no recent update". */
export const STUCK_AFTER = 10 * MINUTE;

/** Unknown values are shown as this, never as 0. */
export const UNKNOWN = "—";

/** Seconds or milliseconds to milliseconds; 0 when missing. */
export const ms = (stamp: number | undefined | null) => !stamp ? 0 : stamp < 1e12 ? stamp * 1000 : stamp;

/** Top-level runs only (no sub-agent children). */
export const isTopLevel = (run: Run) => !run.ParentRunID;
export const topLevelRuns = (runs: readonly Run[]) => runs.filter(isTopLevel);

export function ago(stamp: number, now: number, t: Translate) {
  if (!stamp) return UNKNOWN;
  const minutes = Math.max(0, Math.floor((now - ms(stamp)) / MINUTE));
  if (minutes < 1) return t("just now", "たった今");
  if (minutes < 60) return t(`${minutes} min ago`, `${minutes} 分前`);
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t(`${hours} h ago`, `${hours} 時間前`);
  const days = Math.floor(hours / 24);
  return t(`${days} d ago`, `${days} 日前`);
}

/** Duration as "m:ss" under an hour, else "h:mm". */
export function clockDuration(duration: number) {
  const seconds = Math.max(0, Math.floor(duration / 1000));
  if (seconds < 3600) return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
  const minutes = Math.floor(seconds / 60);
  return `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, "0")}`;
}

export function clock(time: number) {
  return new Date(ms(time)).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
}

/** "Updated 3 min ago" footnote from a feed's fetchedAt. */
export function updatedText(fetchedAt: number | undefined, now: number, t: Translate) {
  if (!fetchedAt) return undefined;
  const when = ago(fetchedAt, now, t);
  return t(`Updated ${when}`, `${when}に更新`);
}

export function localDay(time: number) {
  const date = new Date(time);
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

export function folderName(path: string) {
  return path.replace(/[\\/]+$/, "").split(/[\\/]/).at(-1) || path;
}

/** Absolute paths become their file name; URLs and relative paths stay. */
export function shortenPaths(text: string) {
  return text.replace(/(?<![\w:/.\\-])(?:[A-Za-z]:[\\/]|\\\\|\/)(?:[^\s\\/:"'`<>|]+[\\/])+([^\s\\/:"'`<>|]+)/g, "$1");
}

export function sessionFolder(data: Pick<NextHomeData, "sessionProjects">, session: Session) {
  return data.sessionProjects?.[session.id] || session.cwd || "";
}

/** The project a folder belongs to, else the folder name; never a raw path. Nothing for a thread's own temporary folder: its name is an ID. */
export function projectName(data: Pick<NextHomeData, "projects">, path: string) {
  const inside = path ? resolveSessionProject(path, "", data.projects as Project[]) : "";
  if (!inside && isTemporaryWorkspace(path)) return "";
  const key = projectKey(inside || path);
  return data.projects.find((project) => projectKey(project.path) === key)?.name || folderName(inside || path);
}

export function sessionTitle(data: Pick<NextHomeData, "sessions">, id: string, fallback: string) {
  return data.sessions.find((session) => session.id === id)?.title?.trim() || fallback;
}

/** Project name of a session (via sessionProjects / cwd), "" when none. */
export function sessionProjectName(data: Pick<NextHomeData, "sessions" | "sessionProjects" | "projects">, id: string) {
  const session = data.sessions.find((item) => item.id === id);
  const folder = session ? sessionFolder(data, session) : "";
  return folder ? projectName(data, folder) : "";
}

const TARGET_KEYS = ["command", "cmd", "file_path", "path", "pattern", "url", "query", "glob"];

/** One line (at most 120 characters) naming what an approval acts on. */
export function approvalTarget(args: string): string {
  const raw = (args || "").trim();
  if (!raw) return "";
  let value: unknown = raw;
  try { value = JSON.parse(raw); } catch {  }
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

export function approvalTitle(approval: Approval, t: Translate): string {
  const tool = approval.tool || t("Command", "コマンド");
  const target = approvalTarget(approval.args);
  return target ? `${tool}: ${target}` : tool;
}

export type Waiting = {
  key: string;
  kind: WaitingKind;
  id: string;
  session: string;
  /** Approval title, question text or plan summary. */
  label: string;
  /** Requested / created time (seconds or ms; pass through ms()). */
  at?: number;
  expiresAt?: number;
  runId?: string;
};

/** Pending approvals, questions and plans, oldest first. */
export function waitingItems(data: Pick<NextHomeData, "approvals" | "questions" | "plans">, t: Translate): Waiting[] {
  const approvals = data.approvals.filter(isPending)
    .map((approval): Waiting => ({ key: `a:${approval.id}`, kind: "approval", id: approval.id, session: approval.session, label: approvalTitle(approval, t), at: approval.requested_at, expiresAt: approval.expires_at, runId: approval.run_id }));
  const questions = (data.questions ?? []).filter(isPending)
    .map((question): Waiting => ({ key: `q:${question.id}`, kind: "question", id: question.id, session: question.session, label: question.questions[0]?.question ?? "", at: question.created_at, expiresAt: question.expires_at, runId: question.run_id }));
  const plans = (data.plans ?? [])
    .map((plan): Waiting => ({ key: `p:${plan.session}`, kind: "plan", id: `${plan.session}:${plan.version}`, session: plan.session, label: plan.summary, at: plan.created_at }));
  return [...approvals, ...questions, ...plans].sort((a, b) => ms(a.at) - ms(b.at));
}

export function resultTone(run: Run): Tone {
  return DONE.has(run.Status) ? "done" : FAILED.has(run.Status) ? "failed" : UNCLEAR.has(run.Status) ? "unclear" : STOPPED.has(run.Status) ? "stopped" : RUNNING.has(run.Status) ? "running" : "unknown";
}

export function resultWord(run: Run, t: Translate) {
  return DONE.has(run.Status) ? t("Done", "完了") : FAILED.has(run.Status) ? t("Failed", "失敗") : UNCLEAR.has(run.Status) ? runStatusLabel(run.Status, t) : STOPPED.has(run.Status) ? t("Stopped", "止めた")
    : RUNNING.has(run.Status) ? t("Running", "実行中") : WAITING.has(run.Status) ? t("Queued", "待ち") : UNKNOWN;
}

export const countOf = (runs: readonly Run[], tone: Tone) => runs.filter((run) => resultTone(run) === tone).length;

/** The results of these runs by kind. An unknown outcome is rare, so it is named only when there is one. */
export function resultParts(runs: readonly Run[], t: Translate) {
  const part = (tone: Tone, label: string) => ({ key: tone, label, value: countOf(runs, tone), tone });
  return [
    part("done", t("Done", "完了")),
    part("failed", t("Failed", "失敗")),
    part("unclear", runStatusLabel("interrupted_unknown", t)),
    part("stopped", t("Stopped", "止めた")),
  ].filter((item) => item.key !== "unclear" || item.value > 0);
}

/** The Home-wide project for code widgets: the saved choice, the only project, or the project of the latest thread. */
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

/** Non-archived sessions, most recently updated first. */
export function recentSessions(data: Pick<NextHomeData, "sessions">) {
  return data.sessions.filter((session) => !session.archived).sort((a, b) => ms(b.updated_at) - ms(a.updated_at));
}

/** The FeedContext the board used for this data, so a view can rebuild the same paths. */
export function feedContextFor(data: Pick<NextHomeData, "sessions" | "project" | "feeds">): FeedContext {
  const recent = recentSessions(data).slice(0, 10).map((session) => session.id);
  return { project: data.project, latestSession: recent[0] || "", recentSessions: recent, feeds: data.feeds };
}

/** The feed for a path in this data (lookup by feedKey). */
export function feedIn(data: Pick<NextHomeData, "feeds">, path: string): Feed | undefined {
  return readFeed(data.feeds, path);
}

// Size tiers. A widget derives how much of its one vector to show from cells.
export const area = (cells: Cells) => cells.w * cells.h;
export const isOneByOne = (cells: Cells) => cells.w === 1 && cells.h === 1;
export const between = (value: number, low: number, high: number) => value >= low && value <= high;
/** One-line list rows that fit in h cells: 1, 4, 7, 10 ... */
export const rowsFit = (h: number) => h <= 1 ? 1 : 3 * h - 2;
/** Dials side by side, then rows of them: one row at two cells high, one more per cell. */
export const dialsFit = (cells: Cells) => Math.max(1, cells.w) * Math.max(1, cells.h - 1);
/** Two-line list rows that fit in h cells: 1, 3, 5, 8 ... */
export const twoLineRowsFit = (h: number) => h <= 1 ? 1 : h === 2 ? 3 : h === 3 ? 5 : 8 + (h - 4) * 3;
