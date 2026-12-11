// The 10 kinds that can be added to the new Home (widget spec section 2).
import { useState, type ReactNode } from "react";
import { RefreshCw } from "lucide-react";
import { Bars } from "./charts";
import type { WidgetSize } from "./gridLayout";
import type { Feed } from "./feeds";
import { feedKey, feedPathsFor } from "./feeds";
import { projectKey } from "./gitSummary";
import type { NextHomeActions, NextHomeData, WidgetView } from "./widgets";
import type { WidgetKindId } from "./widgetKinds";

type Translate = (english: string, japanese: string) => string;
export type PlanItem = { id: string; title: string; date: string; done: boolean };
export type BackupRecord = { id: string; label: string; date: string };
export type LocalLists = {
  plans: PlanItem[];
  savePlans: (items: PlanItem[]) => void;
  backups: BackupRecord[];
  saveBackups: (items: BackupRecord[]) => void;
};

const DAY = 24 * 60 * 60 * 1000;
const ms = (stamp: number | undefined) => !stamp ? 0 : stamp < 1e12 ? stamp * 1000 : stamp;
const obj = (value: unknown) => value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
const list = (value: unknown): Record<string, unknown>[] | undefined => {
  const items = Array.isArray(value) ? value : obj(value)?.items;
  return Array.isArray(items) ? items.map(obj).filter((item): item is Record<string, unknown> => !!item) : undefined;
};
const str = (value: unknown) => typeof value === "string" ? value : "";
const num = (value: unknown) => typeof value === "number" && Number.isFinite(value) ? value : undefined;
const localDay = (time: number) => { const date = new Date(time); return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`; };

export function feedContext(data: NextHomeData) {
  const latest = [...data.sessions].filter((session) => !session.archived).sort((a, b) => ms(b.updated_at) - ms(a.updated_at))[0];
  return { project: data.changesProject || data.projects[0]?.path || "", latestSession: latest?.id || "" };
}

function feedFor(id: WidgetKindId, data: NextHomeData, index = 0, view?: string): Feed | undefined {
  const path = feedPathsFor(id, feedContext(data), view)[index];
  return path ? data.feeds?.[feedKey(path)] : undefined;
}

function failedOrLoading(feed: Feed | undefined, actions: NextHomeActions, t: Translate, what: [string, string]): WidgetView | undefined {
  if (!feed || feed.state === "loading") return { state: "loading" };
  if (feed.state === "failed") return { state: "failed", message: t(`${what[0]} could not be read: ${feed.message}`, `${what[1]}を読めませんでした: ${feed.message}`), retry: actions.refresh };
  return undefined;
}

const rows = (items: ReactNode[]) => <ul className="nh-rows">{items}</ul>;
const row = (key: string, main: string, sub?: string, meta?: string, onClick?: () => void, tone?: string) => <li key={key}>
  {onClick
    ? <button type="button" className="nh-row" data-result={tone} onClick={onClick}><span className="nh-row-main"><strong>{main}</strong>{sub && <small>{sub}</small>}</span>{meta && <span className="nh-row-meta">{meta}</span>}</button>
    : <div className="nh-row" data-result={tone}><span className="nh-row-main"><strong>{main}</strong>{sub && <small>{sub}</small>}</span>{meta && <span className="nh-row-meta">{meta}</span>}</div>}
</li>;

/** Plain bars from parallel lists of values and labels. */
function SimpleBars({ values, labels, label }: { values: number[]; labels: string[]; label: string }) {
  return <Bars columns={values.map((value, index) => ({ label: labels[index], values: [value] }))} label={label} />;
}

function commitsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const project = feedContext(data).project;
  if (!project) return { state: "unavailable", answer: "—", answerLabel: t("No project chosen", "プロジェクト未設定"), message: t("Choose a project in the Changes widget, or add one.", "変更のウィジェットでプロジェクトを選ぶか、足してください。") };
  const feed = feedFor("commits", data);
  const waiting = failedOrLoading(feed, actions, t, ["Commits", "コミット"]);
  if (waiting) return waiting;
  const commits = list((feed as { value: unknown }).value)?.filter((commit) => str(commit.hash) && str(commit.subject)) ?? [];
  const today = localDay(data.now);
  const todayCount = commits.filter((commit) => !Number.isNaN(Date.parse(str(commit.date))) && localDay(Date.parse(str(commit.date))) === today).length;
  const answer = String(todayCount);
  const answerLabel = t(`${todayCount} commits today`, `今日のコミット ${todayCount}`);
  const open = actions.openProject ? { label: t("Open Git", "Git を開く"), onClick: () => actions.openProject?.(project) } : undefined;
  if (!commits.length) return { state: "empty", answer, answerLabel, action: open, message: t("No commits yet.", "まだコミットがありません。") };
  if (size === "small") return { state: "ready", answer, answerLabel, children: null };
  return {
    state: "ready", answer, answerLabel, action: open,
    partial: size === "large" ? t("Branches that are behind are not shown yet.", "遅れているブランチはまだ出していません。") : undefined,
    children: rows(commits.slice(0, size === "medium" ? 5 : 10).map((commit) => row(str(commit.hash), str(commit.subject), `${str(commit.hash).slice(0, 7)} ${str(commit.author)}`, Number.isNaN(Date.parse(str(commit.date))) ? "" : new Date(Date.parse(str(commit.date))).toLocaleDateString(undefined, { month: "numeric", day: "numeric" })))),
  };
}

function releasesView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const feed = feedFor("releases", data);
  const waiting = failedOrLoading(feed, actions, t, ["Releases", "リリース"]);
  if (waiting) return waiting;
  const update = obj((feed as { value: unknown }).value);
  const notes = (Array.isArray(update?.notes) ? update.notes : []).map(obj).filter((note): note is Record<string, unknown> => !!note && !!str(note.version) && !Number.isNaN(Date.parse(str(note.date))))
    .sort((a, b) => Date.parse(str(b.date)) - Date.parse(str(a.date)));
  if (!notes.length) return { state: "empty", answer: "—", answerLabel: t("No release yet", "公開なし"), message: t("Nothing has been published yet.", "まだ公開がありません。") };
  const days = Math.max(0, Math.floor((data.now - Date.parse(str(notes[0].date))) / DAY));
  const answer = t(`${days} d ago`, `${days} 日前`);
  const answerLabel = t(`Last release ${notes[0].version}, ${days} days ago`, `最後の公開 ${str(notes[0].version)}、${days} 日前`);
  if (size === "small") return { state: "ready", answer, answerLabel, children: null };
  if (size === "medium") return { state: "ready", answer, answerLabel, children: rows(notes.slice(0, 5).map((note) => row(str(note.version), str(note.version), Array.isArray(note.notes) ? str(note.notes[0]) : "", new Date(Date.parse(str(note.date))).toLocaleDateString()))) };
  const recent = notes.slice(0, 8).reverse();
  const gaps = recent.slice(1).map((note, index) => Math.max(0, Math.round((Date.parse(str(note.date)) - Date.parse(str(recent[index].date))) / DAY)));
  return { state: "ready", answer, answerLabel, children: gaps.length ? <SimpleBars values={gaps} labels={recent.slice(1).map((note) => str(note.version))} label={t("Days between releases", "公開の間隔（日）")} /> : <p className="nh-note">{t("One release so far.", "公開はまだ 1 回です。")}</p> };
}

function compact(value: number) {
  return value >= 1e6 ? `${(value / 1e6).toFixed(1)}M` : value >= 1e3 ? `${(value / 1e3).toFixed(1)}k` : String(value);
}

function usageView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const feed = feedFor("usage", data);
  const waiting = failedOrLoading(feed, actions, t, ["Usage", "使用量"]);
  if (waiting) return waiting;
  const report = obj((feed as { value: unknown }).value);
  // A run on the server's default model is recorded with no model name; it still counts.
  const models = (Array.isArray(report?.models) ? report.models : []).map(obj)
    .filter((model): model is Record<string, unknown> => !!model)
    .map((model) => ({ name: str(model.model) || t("Server default model", "サーバーの既定のモデル"), tokens: (num(model.input_tokens) ?? 0) + (num(model.output_tokens) ?? 0), known: num(model.input_tokens) !== undefined && num(model.output_tokens) !== undefined, cost: num(model.cost) }))
    .sort((a, b) => b.tokens - a.tokens);
  const settings = actions.openSettings ? { label: t("Models", "モデル"), onClick: actions.openSettings } : undefined;
  if (!models.length) return { state: "empty", answer: "—", answerLabel: t("No usage recorded", "記録なし"), action: settings, message: t("No model usage is recorded yet.", "まだモデルの使用量の記録がありません。") };
  const total = models.reduce((sum, model) => sum + model.tokens, 0);
  const answer = t(`${compact(total)} tokens`, `${compact(total)} トークン`);
  const answerLabel = t(`${total} tokens recorded`, `記録された ${total} トークン`);
  const partial = t("Totals since recording began; daily figures are not recorded.", "記録を始めてからの合計です。日ごとの量は記録されていません。");
  if (size === "small") return { state: "ready", answer, answerLabel, partial, children: null };
  return { state: "ready", answer, answerLabel, action: settings, partial, children: rows(models.slice(0, size === "medium" ? 5 : 10).map((model) => row(model.name, model.name, model.cost !== undefined ? `$${model.cost.toFixed(2)}` : undefined, model.known ? compact(model.tokens) : "—"))) };
}

const DAILY_DAYS = 14;
/** Dollars; a cost too small for cents reads "<$0.01", never "$0.00". */
const money = (value: number) => value > 0 && value < 0.005 ? "<$0.01" : `$${value.toFixed(2)}`;

/** Usage per local day for the last 14 days. Days before recording began get no bar, only "Not recorded". */
function usageDailyView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const feed = feedFor("usage", data, 0, "daily");
  const waiting = failedOrLoading(feed, actions, t, ["Usage", "使用量"]);
  if (waiting) return waiting;
  const report = obj((feed as { value: unknown }).value);
  const since = str(report?.recording_since);
  const recorded = new Map((Array.isArray(report?.days) ? report.days : []).map(obj).filter((day): day is Record<string, unknown> => !!day && /^\d{4}-\d{2}-\d{2}$/.test(str(day.day)))
    .map((day) => [str(day.day), { tokens: (num(day.input_tokens) ?? 0) + (num(day.output_tokens) ?? 0), unknown: num(day.unknown) ?? 0, cost: num(day.cost) ?? null }]));
  const settings = actions.openSettings ? { label: t("Models", "モデル"), onClick: actions.openSettings } : undefined;
  if (!since) return { state: "empty", answer: "—", answerLabel: t("No usage recorded", "記録なし"), action: settings, message: t("Daily usage is recorded from the next model call on.", "日ごとの使用量は、次にモデルを使ったときから記録されます。") };
  const days = Array.from({ length: DAILY_DAYS }, (_, index) => localDay(data.now - (DAILY_DAYS - 1 - index) * DAY));
  // A day after recording began that the server did not send counts as zero; a day before it is not recorded.
  const shown = days.map((day) => ({ day, missing: day < since, use: recorded.get(day) ?? { tokens: 0, unknown: 0, cost: 0 } }));
  const kept = shown.filter((day) => !day.missing);
  const tokens = kept.reduce((sum, day) => sum + day.use.tokens, 0);
  const costKnown = kept.length > 0 && kept.every((day) => day.use.cost !== null);
  const cost = kept.reduce((sum, day) => sum + (day.use.cost ?? 0), 0);
  const unknown = kept.reduce((sum, day) => sum + day.use.unknown, 0);
  const span = kept.length;
  const answer = costKnown ? money(cost) : t(`${compact(tokens)} tokens`, `${compact(tokens)} トークン`);
  const answerLabel = costKnown
    ? t(`${money(cost)} over the last ${span} days, ${tokens} tokens`, `直近 ${span} 日で ${money(cost)}、${tokens} トークン`)
    : t(`${tokens} tokens over the last ${span} days`, `直近 ${span} 日で ${tokens} トークン`);
  const notes = [
    !costKnown ? t("Cost is not shown: a model used has no price.", "値段のないモデルを使ったため、費用は出していません。") : "",
    unknown > 0 ? t(`${unknown} calls did not report their tokens.`, `${unknown} 回の呼び出しはトークン数が分かりません。`) : "",
  ].filter(Boolean).join(" ");
  const short = (day: string) => day.slice(5).replace("-", "/");
  const chart = <Bars
    columns={shown.map((day, index) => ({
      label: day.missing ? short(day.day) : `${short(day.day)} ${t(`${day.use.tokens} tokens`, `${day.use.tokens} トークン`)}${day.use.cost ? ` ${money(day.use.cost)}` : ""}`,
      short: index % 7 === 0 || index === DAILY_DAYS - 1 ? short(day.day) : "",
      values: [day.use.tokens],
      missing: day.missing,
    }))}
    compact={size === "small"}
    missingLabel={t("Not recorded", "記録なし")}
    label={t(`Tokens per day, last ${DAILY_DAYS} days`, `1 日ごとのトークン（${DAILY_DAYS} 日）`)} />;
  if (size === "small") return { state: "ready", answer, answerLabel, children: chart };
  return { state: "ready", answer, answerLabel, action: settings, partial: notes || undefined, children: chart };
}

type Problem = { key: string; name: string; detail: string; tone: "failed" | "unknown" | "warn" };

function connectionsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const [diagnostics, mcp, terminals] = [0, 1, 2].map((index) => feedFor("connections", data, index));
  if ([diagnostics, mcp, terminals].some((feed) => !feed || feed.state === "loading")) return { state: "loading" };
  const problems: Problem[] = [];
  const fine: string[] = [];
  if (!data.connected) problems.push({ key: "server", name: t("Server", "サーバー"), detail: t("Not connected", "つながっていません"), tone: "failed" });
  else fine.push(t("Server", "サーバー"));
  if (diagnostics?.state === "ready") {
    for (const check of (Array.isArray(obj(diagnostics.value)?.checks) ? obj(diagnostics.value)!.checks as unknown[] : []).map(obj)) {
      if (!check || !str(check.name)) continue;
      if (check.status === "fail" || check.status === "warn") problems.push({ key: `check-${str(check.id)}`, name: str(check.name), detail: str(check.detail) || (check.status === "fail" ? t("Failed", "失敗") : t("Warning", "注意")), tone: check.status === "fail" ? "failed" : "warn" });
      else fine.push(str(check.name));
    }
  } else problems.push({ key: "diagnostics", name: t("System checks", "システムの点検"), detail: t("Unknown: could not be read", "分からない（読めませんでした）"), tone: "unknown" });
  if (mcp?.state === "ready") {
    const servers = obj(obj(mcp.value)?.servers) ?? {};
    for (const [name, raw] of Object.entries(servers)) {
      const server = obj(raw);
      if (server?.enabled && server.needsTrust) problems.push({ key: `mcp-${name}`, name: `MCP ${name}`, detail: t("Waiting for trust", "信頼の確認待ち"), tone: "warn" });
      else if (server?.enabled) fine.push(`MCP ${name}`);
    }
  } else problems.push({ key: "mcp", name: "MCP", detail: t("Unknown: could not be read", "分からない（読めませんでした）"), tone: "unknown" });
  if (terminals?.state === "ready") {
    for (const terminal of list(terminals.value) ?? []) {
      const label = t(`Terminal ${str(terminal.cwd).split(/[\\/]/).at(-1) || str(terminal.id)}`, `端末 ${str(terminal.cwd).split(/[\\/]/).at(-1) || str(terminal.id)}`);
      if (terminal.status === "running") fine.push(label);
      else problems.push({ key: `term-${str(terminal.id)}`, name: label, detail: str(terminal.status), tone: "warn" });
    }
  } else problems.push({ key: "terminals", name: t("Terminals", "端末"), detail: t("Unknown: could not be read", "分からない（読めませんでした）"), tone: "unknown" });
  const answer = String(problems.length);
  const answerLabel = t(`${problems.length} problems`, `問題 ${problems.length}`);
  const settings = actions.openSettings ? { label: t("Settings", "設定"), onClick: actions.openSettings } : undefined;
  const problemRows = problems.map((problem) => row(problem.key, problem.name, problem.detail, undefined, undefined, problem.tone === "failed" ? "failed" : undefined));
  if (size === "small") return { state: "ready", answer, answerLabel, children: null };
  if (!problems.length && size === "medium") return { state: "ready", answer, answerLabel, action: settings, children: <p className="nh-note">{t(`All ${fine.length} parts are working.`, `${fine.length} 個とも動いています。`)}</p> };
  if (size === "medium") return { state: "ready", answer, answerLabel, action: settings, children: rows(problemRows.slice(0, 5)) };
  return { state: "ready", answer, answerLabel, action: settings, children: rows([...problemRows, ...fine.slice(0, 12).map((name) => row(`ok-${name}`, name, t("Working", "動いています")))]) };
}

function bytes(value: number) {
  if (value < 1024) return `${value} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let size = value / 1024, unit = 0;
  while (size >= 1024 && unit < units.length - 1) { size /= 1024; unit++; }
  return `${size.toFixed(size < 10 ? 1 : 0)} ${units[unit]}`;
}

function BackupForm({ lists, t }: { lists: LocalLists; t: Translate }) {
  const [label, setLabel] = useState("");
  return <form className="nh-notes-add" onSubmit={(event) => { event.preventDefault(); if (!label.trim()) return; lists.saveBackups([{ id: crypto.randomUUID(), label: label.trim().slice(0, 200), date: new Date().toISOString() }, ...lists.backups].slice(0, 50)); setLabel(""); }}>
    <input aria-label={t("Record a backup you made", "取ったバックアップを記録")} placeholder={t("Where you backed up", "バックアップした場所")} value={label} maxLength={200} onChange={(event) => setLabel(event.target.value)} />
    <button type="submit" className="secondary" disabled={!label.trim()}>{t("Record", "記録")}</button>
  </form>;
}

function restoreView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const storage = feedFor("restore", data, 0);
  const waiting = failedOrLoading(storage, actions, t, ["Storage", "保存領域"]);
  if (waiting) return waiting;
  const stats = obj((storage as { value: unknown }).value);
  const used = num(stats?.db_bytes) ?? 0;
  const reclaim = num(stats?.reclaim_bytes) ?? 0;
  const answer = bytes(used);
  const answerLabel = t(`Database ${bytes(used)}, ${bytes(reclaim)} can be reclaimed`, `データベース ${bytes(used)}、回収できる ${bytes(reclaim)}`);
  const partial = t("Free disk space is not read.", "ディスクの空きはまだ読んでいません。");
  if (size === "small") return { state: "ready", answer, answerLabel, partial, children: null };
  const checkpoints = feedFor("restore", data, 1);
  const files = checkpoints?.state === "ready" ? list(checkpoints.value) ?? [] : [];
  const latest = feedContext(data).latestSession;
  const pointRows = latest && checkpoints?.state === "ready"
    ? [row("checkpoint", t(`Last conversation: ${files.length} files can go back`, `最後の会話：${files.length} ファイルを戻せます`), undefined, undefined, () => actions.openSession(latest))]
    : [row("checkpoint", t("No restore point read", "戻れる地点は読めていません"), checkpoints?.state === "failed" ? checkpoints.message : undefined)];
  const lists = data.lists;
  const backupRows = size === "large" && lists ? lists.backups.slice(0, 5).map((backup) => row(backup.id, backup.label, t("You entered this", "あなたが入力"), new Date(backup.date).toLocaleDateString())) : [];
  return { state: "ready", answer, answerLabel, partial, children: <>{rows([...pointRows, ...backupRows])}{size === "large" && lists && <BackupForm lists={lists} t={t} />}</> };
}

function shortcutsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const items = [
    ...data.sessions.filter((session) => session.pinned && !session.archived).map((session) => ({ key: `s-${session.id}`, name: session.title?.trim() || t("Untitled section", "無題のセクション"), kind: t("Conversation", "会話"), open: () => actions.openSession(session.id) })),
    ...data.projects.filter((project) => project.favorite).map((project) => ({ key: `p-${projectKey(project.path)}`, name: project.name || project.path, kind: t("Project", "プロジェクト"), open: () => actions.openProject?.(project.path) })),
  ];
  const answer = String(items.length);
  const answerLabel = t(`${items.length} pinned`, `固定 ${items.length}`);
  if (!items.length) return { state: "empty", answer, answerLabel, message: t("You can pin conversations and projects you use often from the sidebar.", "よく使う会話とプロジェクトは、サイドバーから固定できます。") };
  return { state: "ready", answer, answerLabel, children: rows(items.slice(0, size === "small" ? 2 : size === "medium" ? 6 : 12).map((item) => row(item.key, item.name, size === "small" ? undefined : item.kind, undefined, item.open))) };
}

function activityView(data: NextHomeData, size: WidgetSize, _actions: NextHomeActions, t: Translate, view?: string): WidgetView {
  if (data.loading || data.runState === "loading") return { state: "loading" };
  const runs = data.runs.map((run) => ({ start: ms(run.CreatedAt || run.UpdatedAt), end: ms(run.EndedAt) }));
  const today = localDay(data.now);
  const todayCount = runs.filter((run) => run.start && localDay(run.start) === today).length;
  const answer = String(todayCount);
  const answerLabel = t(`${todayCount} runs today`, `今日の実行 ${todayCount}`);
  const partial = t("Only the runs loaded on this screen are counted.", "この画面に読み込んだ実行だけを数えています。");
  if (view === "today") {
    const hours = Array.from({ length: 24 }, (_, hour) => ({
      label: t(`${hour}:00`, `${hour} 時`),
      short: hour % 6 === 0 ? String(hour) : "",
      values: [runs.filter((run) => run.start && localDay(run.start) === today && new Date(run.start).getHours() === hour).length],
    }));
    const day = <Bars columns={hours} compact={size === "small"} label={t("Runs per hour today", "今日の 1 時間ごとの実行数")} />;
    if (size !== "large") return { state: "ready", answer, answerLabel, partial: size === "small" ? undefined : partial, children: day };
    const buckets = [[0, 1], [1, 5], [5, 15], [15, 60], [60, Infinity]] as const;
    const durations = runs.filter((run) => run.end > run.start).map((run) => (run.end - run.start) / 60000);
    const spread = buckets.map(([low, high]) => durations.filter((minutes) => minutes >= low && minutes < high).length);
    return { state: "ready", answer, answerLabel, partial, children: <div className="nh-split">{day}<SimpleBars values={spread} labels={[t("<1m", "1分未満"), "1-5m", "5-15m", "15-60m", t("1h+", "1時間以上")]} label={t("How long runs took", "実行にかかった時間")} /></div> };
  }
  if (size === "small") return { state: "ready", answer, answerLabel, children: null };
  const days = Array.from({ length: 7 }, (_, index) => localDay(data.now - (6 - index) * DAY));
  const counts = days.map((day) => runs.filter((run) => run.start && localDay(run.start) === day).length);
  const week = <SimpleBars values={counts} labels={days.map((day) => day.slice(5).replace("-", "/"))} label={t("Runs per day, last 7 days", "1 日ごとの実行数（7 日）")} />;
  if (size === "medium") return { state: "ready", answer, answerLabel, partial, children: week };
  const buckets = [[0, 1], [1, 5], [5, 15], [15, 60], [60, Infinity]] as const;
  const durations = runs.filter((run) => run.end > run.start).map((run) => (run.end - run.start) / 60000);
  const spread = buckets.map(([low, high]) => durations.filter((minutes) => minutes >= low && minutes < high).length);
  return { state: "ready", answer, answerLabel, partial, children: <div className="nh-split">{week}<SimpleBars values={spread} labels={[t("<1m", "1分未満"), "1-5m", "5-15m", "15-60m", t("1h+", "1時間以上")]} label={t("How long runs took", "実行にかかった時間")} /></div> };
}

function PlanForm({ lists, t }: { lists: LocalLists; t: Translate }) {
  const [title, setTitle] = useState("");
  const [date, setDate] = useState("");
  return <form className="nh-notes-add" onSubmit={(event) => { event.preventDefault(); if (!title.trim()) return; lists.savePlans([...lists.plans, { id: crypto.randomUUID(), title: title.trim().slice(0, 200), date, done: false }]); setTitle(""); setDate(""); }}>
    <input aria-label={t("Plan", "予定")} placeholder={t("Add a plan", "予定を足す")} value={title} maxLength={200} onChange={(event) => setTitle(event.target.value)} />
    <input type="date" aria-label={t("Date", "日付")} value={date} onChange={(event) => setDate(event.target.value)} />
    <button type="submit" className="secondary" disabled={!title.trim()}>{t("Add", "足す")}</button>
  </form>;
}

function plansView(data: NextHomeData, size: WidgetSize, _actions: NextHomeActions, t: Translate): WidgetView {
  const lists = data.lists;
  if (!lists) return { state: "unavailable", message: t("Plans are not available here.", "ここでは予定を使えません。") };
  const today = localDay(data.now);
  const weekEnd = localDay(data.now + 6 * DAY);
  const upcoming = lists.plans.filter((plan) => !plan.done).sort((a, b) => (a.date || "9999").localeCompare(b.date || "9999"));
  const week = lists.plans.filter((plan) => plan.date && plan.date >= today && plan.date <= weekEnd);
  const next = upcoming[0];
  const answer = next ? (next.date ? next.date.slice(5).replace("-", "/") : "—") : "0";
  const answerLabel = next ? t(`Next: ${next.title}`, `次：${next.title}`) : t("No plans", "予定なし");
  const toggle = (id: string) => lists.savePlans(lists.plans.map((plan) => plan.id === id ? { ...plan, done: !plan.done } : plan));
  const planRow = (plan: PlanItem) => <li key={plan.id} data-done={plan.done || undefined}><label><input type="checkbox" checked={plan.done} onChange={() => toggle(plan.id)} /><span>{plan.title}</span>{plan.date && <small className="nh-row-meta">{plan.date.slice(5).replace("-", "/")}</small>}</label></li>;
  if (size === "small") return next ? { state: "ready", answer, answerLabel, children: <p className="nh-note">{next.title}</p> } : { state: "empty", answer, answerLabel, message: t("You enter plans yourself.", "予定はあなたが入力します。") };
  const shown = size === "medium" ? (week.length ? week : upcoming).slice(0, 5) : upcoming.slice(0, 8);
  const done = week.filter((plan) => plan.done).length;
  return {
    state: "ready", answer, answerLabel,
    children: <div className="nh-notes">
      {size === "large" && week.length > 0 && <p className="nh-note">{t(`This week: ${done} of ${week.length} done`, `今週：${week.length} 件中 ${done} 件済み`)} <progress value={done} max={week.length} aria-label={t("This week's progress", "今週の進み")} /></p>}
      <PlanForm lists={lists} t={t} />
      {shown.length > 0 ? <ul className="nh-rows nh-todos">{shown.map(planRow)}</ul> : <p className="nh-note">{t("You enter plans yourself.", "予定はあなたが入力します。")}</p>}
    </div>,
  };
}

function safeLink(value: string) {
  try { const url = new URL(value); return ["https:", "http:"].includes(url.protocol) && !url.username && !url.password ? url.href : ""; } catch { return ""; }
}

function newsView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const feed = feedFor("news", data);
  const waiting = failedOrLoading(feed, actions, t, ["News", "ニュース"]);
  if (waiting) return waiting;
  const news = obj((feed as { value: unknown }).value);
  const settings = actions.openSettings ? { label: t("Settings", "設定"), onClick: actions.openSettings } : undefined;
  if (!str(news?.sourceURL)) return { state: "unavailable", answer: "—", answerLabel: t("Not set up", "未設定"), action: settings, message: t("Choose where news comes from in Settings.", "ニュースの読み先を設定で決めます。") };
  const items = (Array.isArray(news?.items) ? news.items : []).map(obj).filter((item): item is Record<string, unknown> => !!item && !!str(item.title));
  const fresh = items.filter((item) => data.now - Date.parse(str(item.published)) < DAY).length;
  const answer = String(fresh);
  const answerLabel = t(`${fresh} new today`, `今日の新着 ${fresh}`);
  if (!items.length) return { state: "empty", answer, answerLabel, message: t("No news in the feed.", "ニュースがありません。") };
  if (size === "small") return { state: "ready", answer, answerLabel, children: null };
  const open = (url: string) => { const safe = safeLink(url); if (safe) window.open(safe, "_blank", "noopener,noreferrer"); };
  return { state: "ready", answer, answerLabel, children: rows(items.slice(0, size === "medium" ? 5 : 10).map((item, index) => row(`${index}-${str(item.url)}`, str(item.title), str(item.source), Number.isNaN(Date.parse(str(item.published))) ? "" : new Date(Date.parse(str(item.published))).toLocaleDateString(undefined, { month: "numeric", day: "numeric" }), safeLink(str(item.url)) ? () => open(str(item.url)) : undefined))) };
}

/** The title row (what sat above the old Home): heading, one line on what the screen is for, live updates and refresh. */
function titleView(data: NextHomeData, size: WidgetSize, actions: NextHomeActions, t: Translate): WidgetView {
  const title = data.title || t("Home", "ホーム");
  const description = data.description || t("Your tasks, updates and projects.", "タスク、更新情報、プロジェクトを確認できます。");
  const live = data.connected ? t("Live updates on", "リアルタイム更新中") : t("Not connected", "未接続");
  return { state: "ready", children: <div className="nh-title">
    <div className="nh-title-text">
      <h1>{title}</h1>
      {size !== "small" && <p title={description}>{description}</p>}
    </div>
    <span className="nh-title-live" data-connected={data.connected || undefined} role="status"><span className="nh-title-dot" aria-hidden="true" />{size === "small" ? <span className="sr-only">{live}</span> : live}</span>
    <button type="button" className="icon nh-title-refresh" aria-label={t("Refresh Home", "ホームを更新")} title={t("Refresh Home", "ホームを更新")} onClick={actions.refresh}><RefreshCw size={15} aria-hidden="true" /></button>
  </div> };
}

export function addableView(id: WidgetKindId, size: WidgetSize, data: NextHomeData, actions: NextHomeActions, t: Translate, view?: string): WidgetView | undefined {
  switch (id) {
    case "commits": return commitsView(data, size, actions, t);
    case "releases": return releasesView(data, size, actions, t);
    case "usage": return view === "daily" ? usageDailyView(data, size, actions, t) : usageView(data, size, actions, t);
    case "connections": return connectionsView(data, size, actions, t);
    case "restore": return restoreView(data, size, actions, t);
    case "shortcuts": return shortcutsView(data, size, actions, t);
    case "activity": return activityView(data, size, actions, t, view);
    case "plans": return plansView(data, size, actions, t);
    case "news": return newsView(data, size, actions, t);
    case "title": return titleView(data, size, actions, t);
    default: return undefined;
  }
}
