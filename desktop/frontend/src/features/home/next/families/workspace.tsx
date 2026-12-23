import type { ReactNode } from "react";
import { FolderClosed, MessageSquare } from "lucide-react";
import type { Project, Session } from "../../../../api";
import { runStatusLabel } from "../../../conversation/stateWords";
import { plainModelID } from "../../../settings/modelSettings";
import { Bars, Facts, Meter, SplitBar, type Part } from "../charts";
import FitList from "../FitList";
import type { Feed } from "../feeds";
import { projectKey, uniqueByFolder } from "../gitSummary";
import type { Cells } from "../gridLayout";
import type { WidgetKindId } from "../widgetKinds";
import type { ChipTone, NextHomeActions, NextHomeData, Translate, WidgetCtx, WidgetImpl, WidgetView } from "../widgetTypes";
import {
  DAY, FAILED, RUNNING, UNCLEAR, UNKNOWN, feedContextFor, feedIn, folderName, isOneByOne, isTopLevel, localDay, ms,
  projectName, rowsFit, sessionFolder, shortenPaths, updatedText, waitingItems,
} from "../widgetUtils";

// ---------------------------------------------------------------------------
// Local helpers (this family only).

const obj = (value: unknown) => value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
const objects = (value: unknown): Record<string, unknown>[] => Array.isArray(value) ? value.map(obj).filter((item): item is Record<string, unknown> => !!item) : [];
const str = (value: unknown) => typeof value === "string" ? value : "";
const num = (value: unknown) => typeof value === "number" && Number.isFinite(value) ? value : undefined;

/** 12345 -> "12.3k"; unknown -> "—". */
export function compactNumber(value: number | undefined) {
  if (value === undefined) return UNKNOWN;
  if (value >= 1e9) return `${(value / 1e9).toFixed(1)}B`;
  if (value >= 1e6) return `${(value / 1e6).toFixed(1)}M`;
  if (value >= 1e3) return `${(value / 1e3).toFixed(value >= 1e5 ? 0 : 1)}k`;
  return String(Math.round(value));
}

/** Bytes in binary units; unknown -> "—". */
export function byteText(value: number | undefined) {
  if (value === undefined) return UNKNOWN;
  if (value < 1024) return `${Math.max(0, Math.round(value))} B`;
  const units = ["KiB", "MiB", "GiB", "TiB", "PiB"];
  let size = value / 1024;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) { size /= 1024; unit++; }
  return `${size.toFixed(size < 10 ? 1 : 0)} ${units[unit]}`;
}

const percent = (part: number, whole: number) => whole > 0 ? `${Math.round((part / whole) * 100)}%` : UNKNOWN;

/** Loading / failed views for one feed; undefined when the feed is ready. */
function feedGate(feed: Feed | undefined, actions: NextHomeActions, t: Translate, what: [string, string]): WidgetView | undefined {
  if (!feed || feed.state === "loading") return { state: "loading" };
  if (feed.state === "failed") return { state: "failed", message: t(`${what[0]} could not be read.`, `${what[1]}を読めませんでした。`), retry: actions.refresh };
  return undefined;
}

type RowProps = { main: string; sub?: string; meta?: string; mark?: ReactNode; result?: string; state?: string; onClick?: () => void; spoken?: string; thread?: string; folder?: string };

function Row({ main, sub, meta, mark, result, state, onClick, spoken, thread, folder }: RowProps) {
  const body = <>
    {mark}
    <span className="nh-row-main"><strong>{main}</strong>{sub && <small>{sub}</small>}</span>
    {meta && <span className="nh-row-meta" data-state={state}>{meta}</span>}
    {spoken && <span className="sr-only">{spoken}</span>}
  </>;
  return onClick
    ? <button type="button" className="nh-row" data-thread-id={thread} data-project-path={folder} data-result={result} title={main} onClick={onClick}>{body}</button>
    : <div className="nh-row" data-result={result} title={main}>{body}</div>;
}

type Item = { key: string; node: ReactNode };

const plainRows = (items: readonly Item[]) => <ul className="nh-rows">{items.map((item) => <li key={item.key}>{item.node}</li>)}</ul>;

/** One-row widgets (h = 1, w >= 2): two items side by side. */
const sideBySide = (items: readonly Item[]) => <div className="nh-split">{items.slice(0, 2).map((item) => <div key={item.key}>{item.node}</div>)}</div>;

/** The list form for the size: side by side at one row, else rows that fit (with "N more"). */
function listFor(cells: Cells, items: readonly Item[], total: number, t: Translate, cap: number) {
  if (cells.h === 1) return sideBySide(items);
  return <FitList t={t} total={total} items={items.slice(0, cap)} />;
}

// ---------------------------------------------------------------------------
// projects — one ranked state per project.

type ProjectState = "waiting" | "failed" | "unclear" | "running" | "changes" | "idle" | "unknown";

const STATE_RANK: ProjectState[] = ["waiting", "failed", "unclear", "running", "changes", "idle", "unknown"];

const STATE_TONE: Record<ProjectState, ChipTone> = { waiting: "needs", failed: "failed", unclear: "needs", running: "running", changes: "warn", idle: "neutral", unknown: "neutral" };

function stateWord(state: ProjectState, t: Translate) {
  switch (state) {
    case "waiting": return t("Waiting for you", "判断待ち");
    case "failed": return t("Failed", "失敗");
    case "unclear": return runStatusLabel("interrupted_unknown", t);
    case "running": return t("Running", "実行中");
    case "changes": return t("Changes", "変更あり");
    case "idle": return t("Idle", "待機");
    default: return UNKNOWN;
  }
}

type ProjectLine = { path: string; name: string; states: ProjectState[]; top: ProjectState; updated: number };

export function projectLines(data: NextHomeData, t: Translate): ProjectLine[] {
  const failedSince = data.now - DAY;
  const waitingSessions = new Set(waitingItems(data, t).map((item) => item.session));
  const runsKnown = data.runState === "ready";
  return uniqueByFolder(data.projects).map((project) => {
    const key = projectKey(project.path);
    const sessions = data.sessions.filter((session) => projectKey(sessionFolder(data, session)) === key);
    const ids = new Set(sessions.map((session) => session.id));
    const mine = data.runs.filter((run) => isTopLevel(run) && (ids.has(run.SessionID) || (!!run.CWD && projectKey(run.CWD) === key)));
    const states: ProjectState[] = [];
    if (sessions.some((session) => waitingSessions.has(session.id))) states.push("waiting");
    if (runsKnown) {
      const recent = mine.filter((run) => ms(run.EndedAt || run.UpdatedAt) >= failedSince);
      if (recent.some((run) => FAILED.has(run.Status))) states.push("failed");
      if (recent.some((run) => UNCLEAR.has(run.Status))) states.push("unclear");
      if (mine.some((run) => RUNNING.has(run.Status))) states.push("running");
    }
    const git = data.git[key] ?? data.gitFor(project.path);
    const gitKnown = git.state === "ready" || git.state === "not-git";
    if (git.state === "ready" && git.files.length > 0) states.push("changes");
    if (!states.length) states.push(runsKnown && gitKnown ? "idle" : "unknown");
    const top = STATE_RANK.find((state) => states.includes(state)) ?? "unknown";
    const updated = Math.max(ms(project.last_used), ...sessions.filter((session) => !session.archived).map((session) => ms(session.updated_at)), 0);
    return { path: project.path, name: project.name || folderName(project.path), states, top, updated };
  }).sort((a, b) => STATE_RANK.indexOf(a.top) - STATE_RANK.indexOf(b.top) || b.updated - a.updated);
}

function projectRow(line: ProjectLine, actions: NextHomeActions, t: Translate, allStates: boolean) {
  const word = allStates ? line.states.map((state) => stateWord(state, t)).join(" · ") : stateWord(line.top, t);
  return <Row main={line.name} folder={line.path} meta={word} state={line.top} result={line.top === "failed" ? "failed" : undefined}
    mark={line.top === "waiting" ? <span className="nh-needs-mark" aria-hidden="true" /> : undefined}
    onClick={actions.openProject ? () => actions.openProject?.(line.path) : undefined} />;
}

function projectsView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  if (data.loading) return { state: "loading" };
  const add = actions.addProject ? { label: t("Add project", "プロジェクトを追加"), onClick: actions.addProject } : undefined;
  const lines = projectLines(data, t);
  if (!lines.length) return { state: "empty", action: add, message: t("No projects yet. Add a folder to work in.", "まだプロジェクトがありません。作業するフォルダを足してください。") };
  const top = lines[0];
  const tone = STATE_TONE[top.top];
  const partial = data.runState !== "ready" ? t("Run states are unknown.", "実行の状態は不明です。") : undefined;
  if (isOneByOne(cells)) {
    return { state: "ready", tone, answer: top.name, answerNote: stateWord(top.top, t), answerLabel: t(`${top.name}: ${stateWord(top.top, t)}`, `${top.name}：${stateWord(top.top, t)}`), partial, children: null };
  }
  if (cells.w >= 5) {
    const capped = lines.slice(0, 24);
    const perColumn = rowsFit(cells.h);
    const shown = capped.slice(0, perColumn * 2);
    const half = Math.ceil(shown.length / 2);
    const hidden = lines.length - shown.length;
    return {
      state: "ready", tone, action: add, partial,
      children: <>
        <div className="nh-split">
          {[shown.slice(0, half), shown.slice(half)].map((column, index) => <ul key={index} className="nh-rows">{column.map((line) => <li key={line.path}>{projectRow(line, actions, t, true)}</li>)}</ul>)}
        </div>
        {hidden > 0 && <p className="nh-note">{t(`${hidden} more`, `ほか ${hidden} 件`)}</p>}
      </>,
    };
  }
  const items = lines.map((line) => ({ key: line.path, node: projectRow(line, actions, t, false) }));
  const cap = cells.w <= 2 && cells.h <= 2 ? (cells.w === 2 && cells.h === 2 ? 4 : 2) : 12;
  return { state: "ready", tone, action: add, partial, children: listFor(cells, items, lines.length, t, cap) };
}

// ---------------------------------------------------------------------------
// pinned — favourite projects, then pinned threads.

type Pinned = { key: string; name: string; kind: "project" | "thread"; project?: string; open: () => void; thread?: string; folder?: string };

function pinnedItems(data: NextHomeData, actions: NextHomeActions, t: Translate): Pinned[] {
  const projects = uniqueByFolder(data.projects).filter((project: Project) => project.favorite).map((project): Pinned => ({
    key: `p:${projectKey(project.path)}`, name: project.name || folderName(project.path), kind: "project", folder: project.path, open: () => actions.openProject?.(project.path),
  }));
  const threads = data.sessions.filter((session: Session) => session.pinned && !session.archived).map((session): Pinned => {
    const folder = sessionFolder(data, session);
    return { key: `s:${session.id}`, name: session.title?.trim() || t("Untitled thread", "無題のスレッド"), kind: "thread", project: folder ? projectName(data, folder) : undefined, thread: session.id, open: () => actions.openSession(session.id) };
  });
  return [...projects, ...threads];
}

const kindWord = (item: Pinned, t: Translate) => item.kind === "project" ? t("Project", "プロジェクト") : t("Thread", "スレッド");

function pinnedRow(item: Pinned, t: Translate, withProject: boolean) {
  const Icon = item.kind === "project" ? FolderClosed : MessageSquare;
  return <Row main={item.name} thread={item.thread} folder={item.folder} sub={withProject && item.kind === "thread" ? item.project : undefined}
    mark={<Icon className="nh-mark" size={14} aria-hidden="true" />} spoken={kindWord(item, t)} onClick={item.open} />;
}

function pinnedView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  if (data.loading) return { state: "loading" };
  const items = pinnedItems(data, actions, t);
  if (!items.length) return { state: "empty", message: t("Pin a thread or add a project to your favorites to open it here.", "スレッドをピンで固定するか、プロジェクトをお気に入りに追加すると、ここから開けます。") };
  const first = items[0];
  if (isOneByOne(cells)) return { state: "ready", answer: first.name, answerNote: kindWord(first, t), answerLabel: t(`${kindWord(first, t)}: ${first.name}`, `${kindWord(first, t)}：${first.name}`), children: null };
  const withProject = cells.w >= 3;
  const cap = cells.w <= 2 && cells.h <= 2 ? (cells.w === 2 && cells.h === 2 ? 4 : 2) : 12;
  const rows = items.slice(0, 12).map((item) => ({ key: item.key, node: pinnedRow(item, t, withProject) }));
  return { state: "ready", children: listFor(cells, rows, items.length, t, cap) };
}

// ---------------------------------------------------------------------------
// connections — server, system checks and MCP servers.

type SystemHealth = "fail" | "warn" | "unknown" | "ok";
type System = { key: string; group: "server" | "checks" | "mcp"; name: string; detail: string; health: SystemHealth };

const HEALTH_RANK: SystemHealth[] = ["fail", "warn", "unknown", "ok"];

function healthWord(health: SystemHealth, t: Translate) {
  return health === "fail" ? t("Failed", "失敗") : health === "warn" ? t("Needs attention", "要確認") : health === "unknown" ? t(`Unknown ${UNKNOWN}`, `不明 ${UNKNOWN}`) : t("Working", "動作中");
}

const CONNECTION_FEEDS = ["/diagnostics", "/mcp"];

export function connectionSystems(data: NextHomeData, t: Translate): System[] {
  const [diagnostics, mcp] = CONNECTION_FEEDS.map((path) => feedIn(data, path));
  const systems: System[] = [{ key: "server", group: "server", name: t("Server", "サーバー"), detail: data.connected ? t("Connected", "接続中") : t("Not connected", "未接続"), health: data.connected ? "ok" : "fail" }];
  if (diagnostics?.state === "ready") {
    for (const check of objects(obj(diagnostics.value)?.checks)) {
      const name = str(check.name) || str(check.id);
      if (!name) continue;
      const health: SystemHealth = check.status === "fail" ? "fail" : check.status === "warn" ? "warn" : check.status === "ok" ? "ok" : "unknown";
      systems.push({ key: `check:${str(check.id) || name}`, group: "checks", name, detail: shortenPaths(str(check.detail)), health });
    }
  } else {
    systems.push({ key: "checks", group: "checks", name: t("System checks", "点検項目"), detail: t("Could not be read", "読めませんでした"), health: "unknown" });
  }
  if (mcp?.state === "ready") {
    for (const [name, raw] of Object.entries(obj(obj(mcp.value)?.servers) ?? {})) {
      const server = obj(raw);
      if (!server?.enabled) continue;
      systems.push({ key: `mcp:${name}`, group: "mcp", name, detail: server.needsTrust ? t("Waiting for trust", "信頼の確認待ち") : "", health: server.needsTrust ? "warn" : "ok" });
    }
  } else {
    systems.push({ key: "mcp", group: "mcp", name: "MCP", detail: t("Could not be read", "読めませんでした"), health: "unknown" });
  }
  return systems;
}

function connectionsView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const feeds = CONNECTION_FEEDS.map((path) => feedIn(data, path));
  if (data.connected && feeds.some((feed) => !feed || feed.state === "loading")) return { state: "loading" };
  if (data.connected && feeds.every((feed) => feed?.state === "failed")) {
    return { state: "failed", message: t("System checks and MCP servers could not be read.", "点検項目と MCP を読めませんでした。"), retry: actions.refresh };
  }
  const systems = connectionSystems(data, t).sort((a, b) => HEALTH_RANK.indexOf(a.health) - HEALTH_RANK.indexOf(b.health));
  const problems = systems.filter((system) => system.health === "fail" || system.health === "warn");
  const unknown = systems.filter((system) => system.health === "unknown");
  const working = systems.filter((system) => system.health === "ok");
  const answer = !data.connected ? t("Not connected", "未接続")
    : problems.length ? t("Problems", "問題あり")
      : unknown.length ? t("Partly unknown", "一部不明") : t("Working", "動作中");
  const tone: ChipTone = !data.connected || problems.some((system) => system.health === "fail") ? "failed" : problems.length ? "warn" : unknown.length ? "neutral" : "done";
  const answerNote = problems.length ? t(`${problems.length} ${problems.length === 1 ? "problem" : "problems"}`, `問題 ${problems.length}`) : undefined;
  const answerLabel = answerNote ? `${answer}, ${answerNote}` : answer;
  const settings = actions.openSettings;
  const action = settings ? { label: t("Settings", "設定"), onClick: settings } : undefined;
  const readyAt = feeds.map((feed) => feed?.state === "ready" ? feed.fetchedAt : 0).filter(Boolean);
  const updated = updatedText(readyAt.length ? Math.min(...readyAt) : undefined, data.now, t);
  const head = { state: "ready" as const, answer, answerNote, answerLabel, tone, action, updated };
  if (isOneByOne(cells)) return { ...head, children: null };
  const row = (system: System) => <Row main={system.group === "mcp" && system.key !== "mcp" ? `MCP ${system.name}` : system.name} sub={system.detail || undefined}
    meta={healthWord(system.health, t)} result={system.health === "fail" ? "failed" : undefined} onClick={settings} />;
  if (cells.w >= 3 && cells.h >= 3) {
    const groups: [System["group"], string][] = [["server", t("Server", "サーバー")], ["checks", t("System checks", "点検項目")], ["mcp", "MCP"]];
    const ordered = groups.map(([group, title]) => ({ group, title, items: systems.filter((system) => system.group === group) }))
      .filter((entry) => entry.items.length)
      .sort((a, b) => HEALTH_RANK.indexOf(a.items[0].health) - HEALTH_RANK.indexOf(b.items[0].health));
    return { ...head, children: <div className="nh-groups">{ordered.map((entry) => <section key={entry.group} aria-label={entry.title}>
      <h3>{entry.title}</h3>
      {plainRows(entry.items.map((system) => ({ key: system.key, node: row(system) })))}
    </section>)}</div> };
  }
  const flagged = [...problems, ...unknown];
  if (!flagged.length) return { ...head, children: <p className="nh-note">{t(`All ${working.length} are working.`, `${working.length} 個とも動作中です。`)}</p> };
  const items = flagged.slice(0, 5).map((system) => ({ key: system.key, node: row(system) }));
  return { ...head, children: listFor(cells, items, flagged.length, t, 5) };
}

// ---------------------------------------------------------------------------
// storage-room — the data disk's room.

function storageView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const feed = feedIn(data, "/storage");
  const gate = feedGate(feed, actions, t, ["Disk space", "空き容量"]);
  if (gate) return gate;
  const stats = obj((feed as { value: unknown }).value);
  const database = num(stats?.db_bytes);
  const reclaim = num(stats?.reclaim_bytes);
  const volume = obj(stats?.disk_volume);
  const total = num(volume?.total_bytes);
  const free = num(volume?.available_bytes) ?? num(volume?.free_bytes);
  const known = total !== undefined && total > 0 && free !== undefined;
  // Without the database size the used part is one "Used" segment, never a 0-sized database.
  const other = known ? Math.max(0, total - free - (database ?? 0)) : undefined;
  const observed = Date.parse(str(stats?.observed_at));
  const updated = updatedText(Number.isNaN(observed) ? (feed?.state === "ready" ? feed.fetchedAt : undefined) : observed, data.now, t);
  const answer = known ? t(`${byteText(free)} free`, `${byteText(free)} 空き`) : UNKNOWN;
  const share = known ? percent(free, total) : undefined;
  const answerLabel = known ? t(`${byteText(free)} free of ${byteText(total)}`, `${byteText(total)} のうち ${byteText(free)} 空き`) : t("Disk size is unknown", "ディスクの大きさは不明");
  const tone: ChipTone = known && free / total < 0.1 ? "warn" : "neutral";
  const partial = known ? undefined : t("Disk size is unknown.", "ディスクの大きさは不明です。");
  const action = actions.openSettings && reclaim !== undefined && reclaim > 0 ? { label: t("Reclaim", "回収"), onClick: actions.openSettings } : undefined;
  const head = { state: "ready" as const, answer, answerNote: share, answerLabel, tone, partial, updated, action };
  if (isOneByOne(cells)) return { ...head, children: null };
  const parts: Part[] = [
    { key: "database", label: t("Database", "データベース"), value: database ?? 0, tone: "series-1", text: byteText(database) },
    { key: "other", label: database !== undefined ? t("Other files", "ほかのファイル") : t("Used", "使用中"), value: other ?? 0, tone: "series-rest", text: byteText(other) },
    { key: "free", label: t("Free", "空き"), value: known ? free : 0, tone: "series-3", text: known ? byteText(free) : UNKNOWN },
  ];
  const disk = known
    ? <SplitBar parts={parts} label={t("Disk use: database, other files, free", "ディスクの内訳：データベース・ほかのファイル・空き")} />
    : <><Facts items={[{ key: "database", label: t("Database", "データベース"), value: byteText(database) }, { key: "disk", label: t("Free", "空き"), value: UNKNOWN }]} /><p className="nh-note">{t("Disk size is unknown.", "ディスクの大きさは不明です。")}</p></>;
  if (cells.h === 1) return { ...head, lead: "line", children: disk };
  if (cells.h === 2) return { ...head, children: <div className="nh-foot-end">{disk}</div> };
  // Three rows and taller: what is inside the database, then what it holds.
  const messages = num(stats?.message_bytes);
  const inside: Part[] | undefined = database !== undefined && messages !== undefined && reclaim !== undefined && messages + reclaim <= database ? [
    { key: "messages", label: t("Messages", "メッセージ"), value: messages, tone: "series-1", text: byteText(messages) },
    { key: "records", label: t("Runs, files and index", "実行・ファイル・索引"), value: database - messages - reclaim, tone: "series-2", text: byteText(database - messages - reclaim) },
    { key: "reclaim", label: t("Reclaimable", "回収できる"), value: reclaim, tone: "series-rest", text: byteText(reclaim) },
  ] : undefined;
  const count = (value: unknown) => num(value)?.toLocaleString() ?? UNKNOWN;
  const facts = [
    { key: "threads", label: t("Threads", "スレッド"), value: count(stats?.sessions) },
    { key: "archived", label: t("Archived", "保管済み"), value: count(stats?.archived) },
    { key: "trash", label: t("In the trash", "ゴミ箱"), value: count(stats?.trashed) },
    { key: "messages", label: t("Messages", "メッセージ"), value: count(stats?.messages) },
  ];
  return { ...head, children: <div className="nh-chart-stack">
    <div className="nh-chart-stack">
      {disk}
      {inside && (cells.w >= 4 || cells.h >= 4) && <section className="nh-inside"><h3>{t("In the database", "データベースの中身")} <b>{byteText(database)}</b></h3><SplitBar parts={inside} label={t("Inside the database: messages, other records, reclaimable", "データベースの中身：メッセージ・ほかの記録・回収できる分")} /></section>}
    </div>
    <Facts items={cells.w <= 2 && cells.h === 3 ? [facts[0], facts[3]] : facts} />
  </div> };
}

// ---------------------------------------------------------------------------
// restore-points — recent threads with files that can go back.

const checkpointPath = (id: string) => `/sessions/${encodeURIComponent(id)}/checkpoints`;

type RestorePoint = { id: string; title: string; project: string; files: number };

function restoreView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  if (data.loading) return { state: "loading" };
  const ids = feedContextFor(data).recentSessions;
  if (!ids.length) return { state: "empty", message: t("No recent threads.", "最近のスレッドがありません。") };
  const feeds = ids.map((id) => ({ id, feed: feedIn(data, checkpointPath(id)) }));
  const loading = feeds.filter(({ feed }) => !feed || feed.state === "loading").length;
  const ready = feeds.filter(({ feed }) => feed?.state === "ready");
  const moved = feeds.filter(({ feed }) => feed?.state === "failed" && feed.status === 409).length;
  const failed = feeds.filter(({ feed }) => feed?.state === "failed" && feed.status !== 409).length;
  if (!ready.length && loading) return { state: "loading" };
  if (!ready.length && failed && !moved) return { state: "failed", message: t("Restore points could not be read.", "戻れる地点を読めませんでした。"), retry: actions.refresh };
  const points: RestorePoint[] = ready.map(({ id, feed }) => {
    const items = objects(obj((feed as { value: unknown }).value)?.items ?? (feed as { value: unknown }).value);
    const session = data.sessions.find((item) => item.id === id);
    const folder = session ? sessionFolder(data, session) : "";
    return { id, title: session?.title?.trim() || t("Untitled thread", "無題のスレッド"), project: folder ? projectName(data, folder) : "", files: items.filter((item) => str(item.action)).length };
  }).filter((point) => point.files > 0);
  const partial = loading || failed ? t(`${loading + failed} of ${ids.length} threads not read yet.`, `${ids.length} 件中 ${loading + failed} 件のスレッドは未確認です。`) : undefined;
  const updated = moved ? t(`${moved} ${moved === 1 ? "thread's" : "threads'"} workspace changed`, `${moved} 件のスレッドは作業フォルダが変わりました`) : undefined;
  const filesText = (files: number) => t(`${files} ${files === 1 ? "file" : "files"} can go back`, `${files} ファイルを戻せる`);
  if (!points.length) return { state: "empty", partial, message: updated ?? t("No recent thread has files to put back.", "最近のスレッドに、戻せるファイルはありません。") };
  const first = points[0];
  if (isOneByOne(cells)) return { state: "ready", answer: first.title, answerNote: filesText(first.files), answerLabel: t(`${first.title}: ${filesText(first.files)}`, `${first.title}：${filesText(first.files)}`), partial, children: null };
  const withProject = cells.w >= 3;
  const cap = cells.w <= 2 && cells.h <= 2 ? (cells.w === 2 && cells.h === 2 ? 4 : 2) : 10;
  const rows = points.slice(0, 10).map((point) => ({ key: point.id, node: <Row main={point.title} thread={point.id} sub={withProject ? point.project || undefined : undefined}
    meta={t(`${point.files} ${point.files === 1 ? "file" : "files"}`, `${point.files} ファイル`)} spoken={t("can go back", "を戻せる")} onClick={() => actions.openSession(point.id)} /> }));
  return { state: "ready", partial, updated, children: listFor(cells, rows, points.length, t, cap) };
}

// ---------------------------------------------------------------------------
// usage-daily — tokens per day.

const USAGE_DAILY = "/usage?bucket=day&days=30";

/** Days shown: the window widens with width. */
export function dailyWindow(cells: Cells) {
  if (cells.w >= 5) return 30;
  if (cells.h === 1) return cells.w === 4 ? 14 : 7;
  return cells.w >= 3 ? 14 : 7;
}

function usageDailyView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const feed = feedIn(data, USAGE_DAILY);
  const gate = feedGate(feed, actions, t, ["Usage", "使用量"]);
  if (gate) return gate;
  const report = obj((feed as { value: unknown }).value);
  const since = str(report?.recording_since);
  if (!since) return { state: "empty", answer: UNKNOWN, answerLabel: t("No usage recorded", "記録なし"), message: t("Daily usage is recorded from the next model call on.", "日ごとの使用量は、次にモデルを使ったときから記録されます。") };
  const recorded = new Map(objects(report?.days).filter((day) => /^\d{4}-\d{2}-\d{2}$/.test(str(day.day)))
    .map((day) => [str(day.day), { tokens: (num(day.input_tokens) ?? 0) + (num(day.output_tokens) ?? 0), unknown: num(day.unknown) ?? 0 }]));
  const today = localDay(data.now);
  const todayUse = today >= since ? recorded.get(today) ?? { tokens: 0, unknown: 0 } : undefined;
  const answer = todayUse ? t(`${compactNumber(todayUse.tokens)} tokens`, `${compactNumber(todayUse.tokens)} トークン`) : UNKNOWN;
  const answerLabel = todayUse ? t(`${todayUse.tokens} tokens today`, `今日 ${todayUse.tokens} トークン`) : t("Today is not recorded", "今日は記録なし");
  const updated = updatedText(feed?.state === "ready" ? feed.fetchedAt : undefined, data.now, t);
  const action = actions.openSettings ? { label: t("Models", "モデル"), onClick: actions.openSettings } : undefined;
  const count = dailyWindow(cells);
  const days = Array.from({ length: count }, (_, index) => localDay(data.now - (count - 1 - index) * DAY));
  const unknownCalls = days.filter((day) => day >= since).reduce((sum, day) => sum + (recorded.get(day)?.unknown ?? 0), 0);
  const partial = unknownCalls > 0 ? t(`${unknownCalls} calls did not report their tokens.`, `${unknownCalls} 回の呼び出しはトークン数が不明です。`) : undefined;
  const head = { state: "ready" as const, answer, answerLabel, answerNote: t("today", "今日"), action, updated, partial };
  if (isOneByOne(cells)) return { ...head, answer: todayUse ? compactNumber(todayUse.tokens) : UNKNOWN, children: null };
  const short = (day: string) => day.slice(5).replace("-", "/");
  const compact = cells.h === 1;
  const chart = <Bars compact={compact} now
    columns={days.map((day, index) => {
      const use = recorded.get(day)?.tokens ?? 0;
      const fromEnd = count - 1 - index;
      const label = short(day);
      return {
        label, missing: day < since, values: [use], spoken: t(`${use} tokens`, `${use} トークン`),
        short: fromEnd === 0 ? t("Today", "今日") : count > 7 ? (index === 0 || (fromEnd % 7 === 0 && index > 2) ? label : "") : label.slice(3),
      };
    })}
    missingLabel={t("Not recorded", "記録なし")}
    label={t(`Tokens per day, last ${count} days`, `1 日ごとのトークン（${count} 日）`)} />;
  if (compact) return { ...head, lead: "line", children: chart };
  if (cells.h <= 2) return { ...head, children: chart };
  // Three rows and taller: the figures behind the same days.
  const kept = days.filter((day) => day >= since).map((day) => ({ day, tokens: recorded.get(day)?.tokens ?? 0 }));
  const sum = kept.reduce((total, day) => total + day.tokens, 0);
  const busiest = kept.reduce<{ day: string; tokens: number } | undefined>((top, day) => day.tokens > (top?.tokens ?? 0) ? day : top, undefined);
  const inputs = objects(report?.days).filter((day) => days.includes(str(day.day)) && str(day.day) >= since).reduce((total, day) => total + (num(day.input_tokens) ?? 0), 0);
  return { ...head, children: <div className="nh-chart-stack">{chart}<Facts items={[
    { key: "total", label: t(`Last ${count} days`, `${count} 日の合計`), value: compactNumber(sum) },
    { key: "mean", label: t("Daily average", "1 日の平均"), value: kept.length ? compactNumber(sum / kept.length) : UNKNOWN },
    { key: "peak", label: t("Busiest day", "最も多い日"), value: busiest ? `${short(busiest.day)} ${compactNumber(busiest.tokens)}` : UNKNOWN },
    { key: "split", label: t("Sent / received", "送信 / 受信"), value: `${compactNumber(inputs)} / ${compactNumber(sum - inputs)}` },
  ].slice(0, cells.w <= 2 ? 2 : 4)} /></div> };
}

// ---------------------------------------------------------------------------
// usage-by-model — share of the last 30 days' tokens.

const USAGE_MODELS = "/usage?since=30d";

type ModelUse = { id: string; name: string; tokens: number; unknownMost: boolean };

function usageByModelView({ cells, data, actions, t }: WidgetCtx): WidgetView {
  const feed = feedIn(data, USAGE_MODELS);
  const gate = feedGate(feed, actions, t, ["Usage", "使用量"]);
  if (gate) return gate;
  const report = obj((feed as { value: unknown }).value);
  const action = actions.openSettings ? { label: t("Models", "モデル"), onClick: actions.openSettings } : undefined;
  const updated = updatedText(feed?.state === "ready" ? feed.fetchedAt : undefined, data.now, t);
  const models: ModelUse[] = objects(report?.models).map((model) => {
    const runs = num(model.runs) ?? 0;
    const unknown = num(model.unknown) ?? 0;
    const id = str(model.model);
    return { id, name: plainModelID(id) || t("Server default model", "サーバーの既定のモデル"), tokens: (num(model.input_tokens) ?? 0) + (num(model.output_tokens) ?? 0), unknownMost: runs > 0 && unknown * 2 > runs };
  }).sort((a, b) => b.tokens - a.tokens);
  if (!models.length) return { state: "empty", answer: UNKNOWN, answerLabel: t("No usage in the last 30 days", "直近 30 日の記録なし"), action, message: t("No model was used in the last 30 days.", "直近 30 日にモデルを使っていません。") };
  const runs = num(report?.runs) ?? 0;
  const unknown = num(report?.unknown) ?? 0;
  const total = models.reduce((sum, model) => sum + model.tokens, 0);
  if ((runs > 0 && unknown * 2 > runs) || total <= 0) {
    return { state: "ready", answer: UNKNOWN, answerLabel: t("Tokens are not reported", "トークンが報告されていません"), action, updated,
      children: isOneByOne(cells) ? null : <p className="nh-note">{t("Tokens are not reported for most calls.", "ほとんどの呼び出しでトークンが報告されていません。")}</p> };
  }
  const top = models[0];
  const topShare = percent(top.tokens, total);
  const answerLabel = t(`${top.name}: ${topShare} of tokens in the last 30 days`, `${top.name}：直近 30 日のトークンの ${topShare}`);
  const partial = unknown > 0 ? t(`${unknown} calls did not report their tokens.`, `${unknown} 回の呼び出しはトークン数が不明です。`) : undefined;
  const head = { state: "ready" as const, answer: topShare, answerNote: cells.w <= 2 && cells.h >= 2 ? undefined : top.name, answerLabel, action, updated, partial };
  if (isOneByOne(cells)) return { ...head, children: null };
  // One bar per model, longest first: the name and its share are written, so no model needs a colour of its own.
  const room = cells.h === 1 ? 1 : cells.h === 2 ? 4 : 8;
  const fits = models.length <= room ? models.length : Math.max(1, room - 1);
  const others = models.slice(fits);
  const line = (key: string, name: string, tokens: number, known: boolean, other = false) => <li key={key}><div className="nh-row" title={name}>
    <span className="nh-row-main"><strong>{name}</strong></span>
    {known && <Meter share={tokens / Math.max(1, top.tokens)} tone={other ? "series-rest" : "accent"} />}
    <span className="nh-row-meta">{!known ? UNKNOWN : cells.w >= 3 ? `${compactNumber(tokens)} · ${percent(tokens, total)}` : percent(tokens, total)}</span>
  </div></li>;
  return {
    ...head,
    children: <div className={cells.h === 2 ? "nh-foot-end" : undefined}><ul className="nh-rows" aria-label={t("Tokens by model, last 30 days", "モデルごとのトークン（30 日）")}>
      {models.slice(0, fits).map((model) => line(model.id, model.name, model.tokens, !model.unknownMost))}
      {others.length > 0 && cells.h > 1 && line("other", t(`Other (${others.length})`, `その他（${others.length}）`), others.reduce((sum, model) => sum + model.tokens, 0), true, true)}
    </ul></div>,
  };
}

// ---------------------------------------------------------------------------

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "projects": { view: projectsView },
  "pinned": { view: pinnedView },
  "connections": { view: connectionsView, feeds: () => CONNECTION_FEEDS },
  "storage-room": { view: storageView, feeds: () => ["/storage"] },
  "restore-points": { view: restoreView, feeds: (ctx) => ctx.recentSessions.slice(0, 10).map(checkpointPath) },
  "usage-daily": { view: usageDailyView, feeds: () => [USAGE_DAILY] },
  "usage-by-model": { view: usageByModelView, feeds: () => [USAGE_MODELS] },
};
