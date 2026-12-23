import type { ReactNode } from "react";
import { query } from "../../../../api";
import { externalGithubURL, githubRunState, githubSetupHint, githubSetupHintJa, type GithubPullRequest, type GithubRun } from "../../../workspace/githubModel";
import { DiffSquares, Diverge, DotStrip, SplitBar, type Tone } from "../charts";
import FitList, { type FitItem } from "../FitList";
import { readFeed, type Feed } from "../feeds";
import { changeMark, middlePath, type GitFile, type GitLineStat } from "../gitSummary";
import type { Cells } from "../gridLayout";
import type { WidgetKindId } from "../widgetKinds";
import type { ChipTone, FeedContext, Translate, WidgetCtx, WidgetImpl, WidgetView } from "../widgetTypes";
import { ago, feedIn, projectName, twoLineRowsFit, UNKNOWN, updatedText } from "../widgetUtils";

// Code family: every widget reads one project (data.project) and answers one question about it.

// ---------- small readers ----------

const obj = (value: unknown) => value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
const str = (value: unknown) => typeof value === "string" ? value : "";
const num = (value: unknown) => typeof value === "number" && Number.isFinite(value) ? value : null;
const items = (value: unknown): Record<string, unknown>[] => {
  const list = Array.isArray(value) ? value : obj(value)?.items;
  return Array.isArray(list) ? list.map(obj).filter((item): item is Record<string, unknown> => !!item) : [];
};
const time = (value: string) => { const parsed = Date.parse(value); return Number.isNaN(parsed) ? 0 : parsed; };

// ---------- feed paths ----------

/** Highest commit row count (4 rows high) plus one to know there are more. */
const COMMIT_LIMIT = 9;
const RELEASE_LIMIT = 10;

export const statusPath = (project: string) => project ? "/git/status" + query({ cwd: project }) : "";
export const branchesPath = (project: string) => project ? "/git/branch-admin" + query({ cwd: project, limit: "50" }) : "";
export const historyPath = (project: string) => project ? "/git/history" + query({ cwd: project, limit: String(COMMIT_LIMIT) }) : "";
export const releasesPath = (project: string) => project ? "/github/releases" + query({ cwd: project, limit: String(RELEASE_LIMIT) }) : "";
/** The server caps limit at 50. Without a default branch the runs of every branch are read. */
export const ciRunsPath = (project: string, repo: string, branch: string) =>
  "/github/runs" + query({ cwd: project, repo, ...(branch ? { branch } : {}), limit: "50" });

type BranchItem = { name: string; local: boolean; upstream: string; ahead: number | null; behind: number | null };
type BranchAdmin = { items: BranchItem[]; repository: string; defaultBranch: string };

function readBranchAdmin(value: unknown): BranchAdmin {
  const record = obj(value);
  return {
    items: items(value).map((item) => ({ name: str(item.name), local: item.local === true, upstream: str(item.upstream), ahead: num(item.ahead), behind: num(item.behind) })).filter((item) => item.name),
    repository: str(record?.repository),
    defaultBranch: str(record?.defaultBranch),
  };
}

/** CI runs path for this context once the branch summary has named the repository. */
function ciRunsPathFrom(project: string, feed: Feed | undefined) {
  if (feed?.state !== "ready") return "";
  const admin = readBranchAdmin(feed.value);
  return admin.repository ? ciRunsPath(project, admin.repository, admin.defaultBranch) : "";
}

// ---------- shared states ----------

type Got<T> = { value: T } | { view: WidgetView };

/** No server or no project: nothing this family can read. */
function projectGate({ data, t }: WidgetCtx): WidgetView | undefined {
  if (!data.connected) return { state: "unavailable", answer: UNKNOWN, answerTone: "muted", answerLabel: t("Not connected", "未接続"), message: t("Not connected to the server.", "サーバーにつながっていません。") };
  if (data.project) return undefined;
  if (!data.projects.length) return { state: "unavailable", answer: UNKNOWN, answerTone: "muted", answerLabel: t("No project", "プロジェクトなし"), message: t("Add a project to see its code.", "プロジェクトを足すと、そのコードが見られます。") };
  return { state: "unavailable", answer: UNKNOWN, answerTone: "muted", answerLabel: t("No project chosen", "プロジェクト未設定"), message: t("Choose a project for this widget in edit mode.", "編集でこのウィジェットのプロジェクトを選んでください。") };
}

function notGit(ctx: WidgetCtx, name: string): WidgetView {
  const { t } = ctx;
  return { state: "unavailable", answer: UNKNOWN, answerTone: "muted", answerLabel: t("Not a Git folder", "Git のフォルダではありません"), detail: name, message: t(`${name} is not a Git folder.`, `${name} は Git のフォルダではありません。`) };
}

function notOnGithub(ctx: WidgetCtx, name: string, hint: string): WidgetView {
  const { t, actions } = ctx;
  return {
    state: "unavailable", answer: UNKNOWN, answerTone: "muted", answerLabel: t("Not connected to GitHub", "GitHub 未接続"), detail: name,
    action: actions.openSettings ? { label: t("Open settings", "設定を開く"), onClick: actions.openSettings } : undefined,
    message: hint ? t(`Not connected to GitHub. ${hint}`, `GitHub につながっていません。${githubSetupHintJa(hint)}`) : t("Not connected to GitHub.", "GitHub につながっていません。"),
  };
}

/** A ready feed value, or the loading / unavailable / failed view for it. Raw server errors are not shown. */
function feedOr(ctx: WidgetCtx, feed: Feed | undefined, name: string, what: [string, string], github = false): Got<{ value: unknown; fetchedAt: number }> {
  const { t, actions } = ctx;
  if (!feed || feed.state === "loading") return { view: { state: "loading", detail: name } };
  if (feed.state === "ready") return { value: { value: feed.value, fetchedAt: feed.fetchedAt } };
  if (/not a git repository/i.test(feed.message)) return { view: notGit(ctx, name) };
  if (github) {
    const hint = githubSetupHint(feed.message);
    if (hint || feed.status === 400) return { view: notOnGithub(ctx, name, hint || "This project has no GitHub remote (origin) yet.") };
  }
  return { view: { state: "failed", detail: name, message: t(`${what[0]} could not be read.`, `${what[1]}を読めませんでした。`), retry: actions.refresh } };
}

type GitReady = { files: GitFile[]; lines?: { stats: GitLineStat[]; truncated: boolean }; fetchedAt?: number };

function gitOr(ctx: WidgetCtx, name: string): Got<GitReady> {
  const { t, actions, data } = ctx;
  const summary = data.gitFor(data.project);
  if (summary.state === "loading") return { view: { state: "loading", detail: name } };
  if (summary.state === "not-git") return { view: notGit(ctx, name) };
  if (summary.state === "failed") return { view: { state: "failed", detail: name, message: t("Git status could not be read.", "Git の状態を読めませんでした。"), retry: actions.refresh } };
  return { value: summary };
}

type GithubReady = { repo: string; prs: GithubPullRequest[]; runs: GithubRun[]; runsFailed: boolean; truncated: boolean; fetchedAt?: number };

function githubOr(ctx: WidgetCtx, name: string): Got<GithubReady> {
  const { t, actions, data } = ctx;
  const summary = data.githubFor(data.project);
  if (summary.state === "loading") return { view: { state: "loading", detail: name } };
  if (summary.state === "none") return { view: notOnGithub(ctx, name, "") };
  if (summary.state === "setup") return { view: notOnGithub(ctx, name, summary.hint) };
  if (summary.state === "failed") return { view: { state: "failed", detail: name, message: t("GitHub could not be read.", "GitHub を読めませんでした。"), retry: actions.refresh } };
  return { value: summary };
}

// ---------- rows ----------

type RowProps = { main: string; graphic?: ReactNode; sub?: string; meta?: string; mark?: string; markWord?: string; title?: string; result?: "failed" | "done"; onClick?: () => void; disabled?: boolean };

function row({ main, graphic, sub, meta, mark, markWord, title, result, onClick, disabled }: RowProps): ReactNode {
  const body = <>
    {mark && <span className="nh-mark" aria-hidden="true">{mark}</span>}
    {markWord && <span className="sr-only">{markWord}: </span>}
    <span className="nh-row-main"><strong>{main}</strong>{sub && <small>{sub}</small>}</span>
    {graphic}
    {meta && <span className="nh-row-meta">{meta}</span>}
  </>;
  return onClick
    ? <button type="button" className="nh-row" title={title} data-result={result} disabled={disabled} onClick={onClick}>{body}</button>
    : <div className="nh-row" title={title} data-result={result}>{body}</div>;
}

const single = (node: ReactNode) => <ul className="nh-rows"><li>{node}</li></ul>;
const fitList = (list: FitItem[], total: number, t: Translate, className?: string) => <FitList items={list} total={total} className={className} t={t} />;

/** Characters of a path that fit in w cells. */
const pathChars = (w: number) => 14 + 16 * Math.max(0, w - 1);

const openGit = ({ actions, data }: WidgetCtx, tab: "changes" | "history", target?: string) => () => {
  if (actions.openProjectGit) actions.openProjectGit(data.project, tab, target);
  else actions.openProject?.(data.project);
};

function openGithub(url: string) {
  const safe = externalGithubURL(url);
  if (safe) window.open(safe, "_blank", "noopener,noreferrer");
}

const day = (stamp: number, language: string) => stamp ? new Date(stamp).toLocaleDateString(language || undefined, { year: "numeric", month: "short", day: "numeric" }) : UNKNOWN;

const projectOf = (ctx: WidgetCtx) => projectName(ctx.data, ctx.data.project);
/** Project name in the header from two rows up (and on wide single rows); smaller forms carry it in the body. */
const headerDetail = (cells: Cells, name: string) => cells.h >= 2 || cells.w >= 3 ? name : undefined;

// ---------- uncommitted-files ----------

const MARK_RANK: Record<string, number> = { "!": 0, M: 1, T: 1, R: 1.5, C: 1.5, A: 2, D: 3, U: 4 };

function markWord(mark: string, t: Translate) {
  switch (mark) {
    case "!": return t("Conflict", "競合");
    case "M": return t("Modified", "変更");
    case "A": return t("Added", "追加");
    case "D": return t("Deleted", "削除");
    case "U": return t("Untracked", "未追跡");
    case "R": return t("Renamed", "名前の変更");
    case "C": return t("Copied", "複製");
    default: return t("Changed", "変更");
  }
}

/** Ordered by mark (! > M > A > D > U), then path; this is not a "latest" order. */
export function orderFiles(files: readonly GitFile[]) {
  return files.map((file) => ({ file, mark: changeMark(file) }))
    .sort((a, b) => (MARK_RANK[a.mark] ?? 1) - (MARK_RANK[b.mark] ?? 1) || a.file.Path.localeCompare(b.file.Path));
}

/** Line budget per height: 4, 7, 11 (a rename takes two lines). */
const fileLines = (h: number) => h <= 1 ? 1 : h === 2 ? 4 : h === 3 ? 7 : 11;

function uncommittedView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t } = ctx;
  const name = projectOf(ctx);
  const got = gitOr(ctx, name);
  if ("view" in got) return got.view;
  const files = orderFiles(got.value.files);
  const count = files.length;
  const answer = t(`${count} files`, `${count} ファイル`);
  const answerLabel = t(`${count} uncommitted files in ${name}`, `${name} のコミット前のファイル ${count}`);
  const detail = headerDetail(cells, name);
  const updated = cells.h >= 2 ? updatedText(got.value.fetchedAt, ctx.data.now, t) : undefined;
  if (!count) return { state: "empty", answer, answerLabel, detail, tone: "done", updated, message: t(`No uncommitted files in ${name}.`, `${name} にコミット前のファイルはありません。`) };
  const tone: ChipTone = files.some((item) => item.mark === "!") ? "failed" : "warn";
  const head = { state: "ready" as const, answer, answerLabel, detail, tone, updated };
  const fileRow = ({ file, mark }: (typeof files)[number], sub?: string) => row({
    main: middlePath(file.Path, pathChars(cells.w)), sub: sub ?? (file.OrigPath ? t(`from ${middlePath(file.OrigPath, pathChars(cells.w))}`, `元 ${middlePath(file.OrigPath, pathChars(cells.w))}`) : undefined),
    mark, markWord: markWord(mark, t), title: file.Path, onClick: openGit(ctx, "changes", file.Path),
  });
  if (cells.w === 1) return { ...head, children: single(row({ main: name, onClick: openGit(ctx, "changes") })) };
  if (cells.h === 1) return { ...head, children: single(fileRow(files[0], cells.w < 3 ? name : undefined)) };
  const budget = fileLines(cells.h);
  const shown: typeof files = [];
  let used = 0;
  for (const item of files) {
    const lines = item.file.OrigPath ? 2 : 1;
    if (used + lines > budget) break;
    shown.push(item);
    used += lines;
  }
  return { ...head, children: fitList(shown.map((item) => ({ key: item.file.Path, node: fileRow(item) })), count, t) };
}

// ---------- changed-lines ----------

type Counted = GitLineStat & { Added: number; Deleted: number };
const isCounted = (stat: GitLineStat | undefined): stat is Counted => !!stat && typeof stat.Added === "number" && typeof stat.Deleted === "number";
const plusMinus = (added: number, deleted: number) => `+${added} −${deleted}`;
/** Bars per height: 4, 7, 10. */
const lineBars = (h: number) => h <= 1 ? 1 : h === 2 ? 4 : h === 3 ? 7 : 10;

function changedLinesView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t, actions } = ctx;
  const name = projectOf(ctx);
  const got = gitOr(ctx, name);
  if ("view" in got) return got.view;
  const detail = headerDetail(cells, name);
  const { files, lines } = got.value;
  const updated = cells.h >= 2 ? updatedText(got.value.fetchedAt, ctx.data.now, t) : undefined;
  if (!files.length) return { state: "empty", updated, answer: plusMinus(0, 0), answerLabel: t(`No uncommitted changes in ${name}`, `${name} にコミット前の変更はありません`), detail, tone: "done", message: t(`No uncommitted changes in ${name}.`, `${name} にコミット前の変更はありません。`) };
  if (!lines) return { state: "failed", answer: UNKNOWN, detail, message: t("Line counts could not be read.", "行数を読めませんでした。"), retry: actions.refresh };
  const byPath = new Map(lines.stats.map((stat) => [stat.Path, stat]));
  const rows = files.map((file) => ({ path: file.Path, stat: byPath.get(file.Path) }))
    .sort((a, b) => (isCounted(b.stat) ? b.stat.Added + b.stat.Deleted : -1) - (isCounted(a.stat) ? a.stat.Added + a.stat.Deleted : -1) || a.path.localeCompare(b.path));
  const known = rows.map((item) => item.stat).filter(isCounted);
  const unknown = rows.length - known.length;
  const added = known.reduce((sum, stat) => sum + stat.Added, 0);
  const deleted = known.reduce((sum, stat) => sum + stat.Deleted, 0);
  const answer = known.length ? plusMinus(added, deleted) : UNKNOWN;
  const answerLabel = known.length ? t(`${added} lines added and ${deleted} removed in ${name}`, `${name} で ${added} 行追加、${deleted} 行削除`) : t("Line counts unknown", "行数は不明");
  const partial = [lines.truncated ? t("Some files were not counted.", "一部のファイルは数えていません。") : "", unknown ? t(`${unknown} files cannot be counted (binary or new).`, `数えられないファイル ${unknown}（バイナリか新しいファイル）。`) : ""].filter(Boolean).join(" ") || undefined;
  const head = { state: "ready" as const, answer, answerLabel, detail, partial, signed: true, updated };
  const display = (stat: GitLineStat | undefined) => isCounted(stat) ? plusMinus(stat.Added, stat.Deleted) : UNKNOWN;
  if (cells.w === 1) return { ...head, children: single(row({ main: name, onClick: openGit(ctx, "changes") })) };
  if (cells.h === 1) {
    const top = rows[0];
    return { ...head, children: single(row({ main: middlePath(top.path, pathChars(cells.w) - 8), sub: cells.w < 3 ? name : undefined, meta: display(top.stat), title: top.path, onClick: openGit(ctx, "changes", top.path) })) };
  }
  const split = known.length > 0 && <SplitBar plain label={t("Lines added and removed", "追加と削除の行数")} parts={[
    { key: "added", label: t("Added", "追加"), value: added, tone: "added" }, { key: "deleted", label: t("Removed", "削除"), value: deleted, tone: "deleted" }]} />;
  // Two columns are too narrow for a path with its figures: the totals, their split and how many files they are in.
  if (cells.w === 2 && cells.h === 2) return { ...head, detail: undefined, updated: undefined, children: <div className="nh-foot-end">{split}
    <button type="button" className="nh-row" onClick={openGit(ctx, "changes")}><span className="nh-row-main"><small>{t(rows.length === 1 ? "1 file" : `${rows.length} files`, `${rows.length} ファイル`)} · {name}</small></span></button></div> };
  const list = rows.slice(0, lineBars(cells.h)).map(({ path, stat }) => ({
    key: path,
    node: <button type="button" className="nh-row" title={path} onClick={openGit(ctx, "changes", path)}>
      <span className="nh-row-main"><strong>{middlePath(path, pathChars(cells.w) - 14)}</strong></span>
      <span className="nh-row-meta">{display(stat)}</span>
      {cells.w > 2 && <DiffSquares added={isCounted(stat) ? stat.Added : undefined} deleted={isCounted(stat) ? stat.Deleted : undefined} />}
    </button>,
  }));
  return { ...head, children: <div className="nh-chart-stack">{split}{fitList(list, rows.length, t)}</div> };
}

// ---------- branch-sync ----------

function syncWords(ahead: number | null, behind: number | null, t: Translate) {
  if (ahead === null || behind === null) return UNKNOWN;
  const parts = [behind > 0 ? t(`${behind} behind`, `${behind} 遅れ`) : "", ahead > 0 ? t(`${ahead} ahead`, `${ahead} 未送信`) : ""].filter(Boolean);
  return parts.length ? parts.join(" · ") : t("In sync", "同期済み");
}

/** Rows per height: 4, 7, 10. */
const branchRows = (h: number) => h <= 1 ? 1 : h === 2 ? 4 : h === 3 ? 7 : 10;

function branchSyncView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t, data } = ctx;
  const name = projectOf(ctx);
  const detail = headerDetail(cells, name);
  if (cells.h === 1 || cells.w === 1) {
    const got = feedOr(ctx, feedIn(data, statusPath(data.project)), name, ["Branch status", "ブランチの状態"]);
    if ("view" in got) return got.view;
    const status = obj(got.value.value);
    const branch = str(status?.Branch) || t("Detached HEAD", "ブランチなし（detached）");
    const upstream = str(status?.Upstream);
    const ahead = upstream ? num(status?.Ahead) : null;
    const behind = upstream ? num(status?.Behind) : null;
    const words = upstream ? syncWords(ahead, behind, t) : UNKNOWN;
    const inSync = !!upstream && ahead === 0 && behind === 0;
    const answerLabel = upstream ? t(`${branch} against ${upstream}: ${words}`, `${branch} と ${upstream}：${words}`) : t(`${branch} has no upstream`, `${branch} に upstream はありません`);
    const tone: ChipTone = !upstream ? "neutral" : inSync ? "done" : "warn";
    const head = { state: "ready" as const, answer: words, answerLabel, answerNote: upstream ? undefined : t("No upstream", "upstream なし"), detail, tone };
    if (cells.w === 1) return { ...head, children: single(row({ main: branch, title: branch, onClick: openGit(ctx, "history", branch) })) };
    return { ...head, children: single(row({ main: `${branch} → ${upstream || UNKNOWN}`, sub: cells.w < 3 ? name : undefined, title: `${branch} → ${upstream || UNKNOWN}`, onClick: openGit(ctx, "history", branch) })) };
  }
  const got = feedOr(ctx, feedIn(data, branchesPath(data.project)), name, ["Branches", "ブランチ"]);
  if ("view" in got) return got.view;
  const local = readBranchAdmin(got.value.value).items.filter((item) => item.local);
  const tracked = local.filter((item) => item.upstream);
  const drifted = tracked.filter((item) => item.ahead !== 0 || item.behind !== 0)
    .sort((a, b) => (b.behind ?? -1) - (a.behind ?? -1) || (b.ahead ?? -1) - (a.ahead ?? -1) || a.name.localeCompare(b.name));
  const inSync = tracked.length - drifted.length;
  const noUpstream = local.length - tracked.length;
  const updated = updatedText(got.value.fetchedAt, data.now, t);
  const foot = [inSync ? t(`${inSync} in sync`, `同期済み ${inSync}`) : "", noUpstream ? t(`${noUpstream} without upstream`, `upstream なし ${noUpstream}`) : ""].filter(Boolean).join(" · ");
  const answer = t(`${drifted.length} out of sync`, `${drifted.length} 本ずれ`);
  const answerLabel = t(`${drifted.length} local branches differ from their upstream in ${name}`, `${name} で upstream とずれているローカルブランチ ${drifted.length}`);
  if (!drifted.length) return { state: "empty", answer, answerLabel, detail, tone: "done", updated, message: tracked.length ? t(`Every branch with an upstream is in sync${noUpstream ? `; ${noUpstream} without upstream` : ""}.`, `upstream のあるブランチはすべて同期済みです${noUpstream ? `（upstream なし ${noUpstream}）` : ""}。`) : t("No local branch has an upstream.", "upstream のあるローカルブランチはありません。") };
  const most = Math.max(1, ...drifted.flatMap((item) => [item.ahead ?? 0, item.behind ?? 0]));
  const list = drifted.slice(0, branchRows(cells.h)).map((item) => ({
    key: item.name,
    node: row({ main: item.name, sub: syncWords(item.ahead, item.behind, t), graphic: <Diverge behind={item.behind} ahead={item.ahead} max={most} />, title: `${item.name} → ${item.upstream}`, onClick: openGit(ctx, "history", item.name) }),
  }));
  return {
    state: "ready", answer, answerLabel, detail, tone: "warn", updated,
    children: <div className="nh-chart-stack">{fitList(list, drifted.length, t)}{foot && <p className="nh-note">{foot}</p>}</div>,
  };
}

// ---------- recent-commits ----------

type Commit = { hash: string; subject: string; author: string; at: number; tags: string[] };

function readCommits(value: unknown): Commit[] {
  return items(value).map((item) => ({
    hash: str(item.hash), subject: str(item.subject), author: str(item.author), at: time(str(item.date)),
    tags: str(item.decorations).split(",").map((part) => part.trim()).filter((part) => part.startsWith("tag: ")).map((part) => part.slice(5)),
  })).filter((commit) => commit.hash && commit.subject);
}

function recentCommitsView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t, data } = ctx;
  const name = projectOf(ctx);
  const detail = headerDetail(cells, name);
  const got = feedOr(ctx, feedIn(data, historyPath(data.project)), name, ["Commits", "コミット"]);
  if ("view" in got) return got.view;
  const commits = readCommits(got.value.value);
  if (!commits.length) return { state: "empty", answer: UNKNOWN, answerTone: "muted", answerLabel: t("No commits yet", "コミットなし"), detail, message: t(`No commits in ${name} yet.`, `${name} にはまだコミットがありません。`) };
  const latest = commits[0];
  const when = (commit: Commit) => commit.at ? ago(commit.at, data.now, t) : UNKNOWN;
  const head = {
    state: "ready" as const, answer: when(latest), answerLabel: t(`Latest commit ${when(latest)}: ${latest.subject}`, `最新のコミット ${when(latest)}：${latest.subject}`), detail, tone: "neutral" as ChipTone,
    updated: cells.h >= 2 ? updatedText(got.value.fetchedAt, data.now, t) : undefined,
  };
  if (cells.h === 1) return { ...head, children: single(row({ main: latest.subject, sub: cells.w < 3 ? name : undefined, meta: latest.hash.slice(0, 7), title: latest.subject, onClick: openGit(ctx, "history", latest.hash) })) };
  const shown = commits.slice(0, twoLineRowsFit(cells.h));
  const more = commits.length > shown.length;
  const list = shown.map((commit) => ({
    key: commit.hash,
    node: row({
      main: commit.subject, title: commit.subject, onClick: openGit(ctx, "history", commit.hash),
      sub: [commit.hash.slice(0, 7), when(commit), ...(cells.w >= 3 ? [commit.author, ...commit.tags] : [])].filter(Boolean).join(" · "),
    }),
  }));
  return { ...head, lead: "line", children: <div className="nh-chart-stack">{fitList(list, shown.length, t, "nh-log")}{more && <p className="nh-note">{t("Older commits are in the project's history.", "それより前はプロジェクトの履歴にあります。")}</p>}</div> };
}

// ---------- open-prs ----------

const prOpened = (pr: GithubPullRequest) => time(str((pr as GithubPullRequest & { createdAt?: unknown }).createdAt));

function openPrsView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t, language } = ctx;
  const name = projectOf(ctx);
  const got = githubOr(ctx, name);
  if ("view" in got) return got.view;
  const { repo, truncated } = got.value;
  const prs = [...got.value.prs].sort((a, b) => prOpened(b) - prOpened(a) || b.number - a.number);
  const count = prs.length;
  const detail = headerDetail(cells, repo || name);
  const answer = cells.h >= 2 ? String(count) : t(`${count} open`, `${count} 件`);
  const answerLabel = t(`${count} open pull requests in ${repo}`, `${repo} の開いている PR ${count}`);
  const partial = truncated && prs.length >= 50 ? t("Showing the latest 50.", "最新 50 件だけ。") : undefined;
  const pulls = `https://github.com/${repo}/pulls`;
  const action = cells.h >= 2 && externalGithubURL(pulls) ? { label: t("Open on GitHub", "GitHub で開く"), onClick: () => openGithub(pulls) } : undefined;
  const updated = cells.h >= 2 ? updatedText(got.value.fetchedAt, ctx.data.now, t) : undefined;
  if (!count) return { state: "empty", answer, answerLabel, detail, tone: "done", action, updated, message: t(`No open pull requests in ${repo}.`, `${repo} に開いている PR はありません。`) };
  const head = { state: "ready" as const, answer, answerLabel, detail, partial, lead: "count" as const, action, updated };
  const prRow = (pr: GithubPullRequest, sub?: string) => row({
    main: `#${pr.number} ${pr.title}`, title: `#${pr.number} ${pr.title}`, sub, disabled: !externalGithubURL(pr.url), onClick: () => openGithub(pr.url),
  });
  if (cells.w === 1) return { ...head, children: single(row({ main: repo.split("/").at(-1) || repo, title: repo, disabled: !externalGithubURL(pulls), onClick: () => openGithub(pulls) })) };
  if (cells.h === 1) return { ...head, children: single(prRow(prs[0])) };
  const list = prs.slice(0, twoLineRowsFit(cells.h)).map((pr) => ({
    key: String(pr.number),
    node: prRow(pr, [pr.isDraft ? t("Draft", "下書き") : "", `${pr.headRefName} → ${pr.baseRefName}`, prOpened(pr) ? day(prOpened(pr), language) : "", cells.w >= 3 ? pr.author?.login ?? "" : ""].filter(Boolean).join(" · ")),
  }));
  return { ...head, children: fitList(list, count, t) };
}

// ---------- failing-checks ----------

function runWord(run: GithubRun, t: Translate) {
  const state = githubRunState(run);
  const ja: Record<string, string> = { Queued: "待ち", Running: "実行中", Passed: "成功", Failed: "失敗", Cancelled: "取り消し", Finished: "終了" };
  return t(state.label, ja[state.label] || state.label);
}

function runTone(run: GithubRun): Tone {
  const state = githubRunState(run);
  if (state.tone === "ok") return "done";
  if (state.tone === "pending") return "running";
  if (state.tone === "bad") return run.conclusion === "cancelled" ? "stopped" : "failed";
  return "unknown";
}

/** The latest run of each workflow@branch, newest first. */
export function latestPerWorkflow(runs: readonly GithubRun[]) {
  const latest = new Map<string, GithubRun>();
  for (const run of [...runs].sort((a, b) => time(b.createdAt) - time(a.createdAt))) {
    const key = `${run.workflowName}@${run.headBranch}`;
    if (!latest.has(key)) latest.set(key, run);
  }
  return [...latest.values()];
}

function failingChecksView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t, data, actions } = ctx;
  const name = projectOf(ctx);
  const got = githubOr(ctx, name);
  if ("view" in got) return got.view;
  const { repo, prs, runs, runsFailed } = got.value;
  const detail = headerDetail(cells, repo || name);
  if (runsFailed) return { state: "failed", answer: UNKNOWN, detail, message: t("CI runs could not be read.", "CI を読めませんでした。"), retry: actions.refresh };
  const admin = feedIn(data, branchesPath(data.project));
  if (!admin || admin.state === "loading") return { state: "loading", detail };
  const defaultBranch = admin.state === "ready" ? readBranchAdmin(admin.value).defaultBranch : "";
  const prByBranch = new Map(prs.map((pr) => [pr.headRefName, pr]));
  const targets = new Set([...(defaultBranch ? [defaultBranch] : []), ...prByBranch.keys()]);
  const relevant = latestPerWorkflow(runs).filter((run) => targets.has(run.headBranch));
  const failing = relevant.filter((run) => githubRunState(run).tone === "bad");
  const partial = defaultBranch ? undefined : t("The default branch is unknown; only pull request branches are checked.", "既定ブランチが分からないので、PR のブランチだけを見ています。");
  const updated = cells.h >= 2 ? updatedText(got.value.fetchedAt, data.now, t) : undefined;
  const where = (run: GithubRun) => {
    const pr = prByBranch.get(run.headBranch);
    return pr ? t(`PR #${pr.number}`, `PR #${pr.number}`) : run.headBranch;
  };
  const whereLong = (run: GithubRun) => {
    const pr = prByBranch.get(run.headBranch);
    return pr ? `PR #${pr.number} ${pr.title}` : run.headBranch;
  };
  if (!failing.length) {
    const passing = relevant.length > 0;
    return {
      state: "empty", detail, partial, updated, tone: passing ? "done" : "neutral",
      answer: passing ? t("Passing", "成功") : UNKNOWN, answerTone: passing ? undefined : "muted",
      answerLabel: passing ? t(`No failing CI in ${repo}`, `${repo} に失敗中の CI はありません`) : t("No CI runs to check", "見る CI がありません"),
      message: passing ? t("No failing CI on the default branch or open pull requests.", "既定ブランチと開いている PR に失敗中の CI はありません。") : t("No CI runs on the default branch or open pull requests yet.", "既定ブランチと開いている PR の CI はまだありません。"),
    };
  }
  const answer = t(`${failing.length} failing`, `${failing.length} 件失敗`);
  const answerLabel = t(`${failing.length} CI workflows failing in ${repo}`, `${repo} で失敗中の CI ${failing.length}`);
  const head = { state: "ready" as const, answer, answerLabel, detail, partial, tone: "failed" as ChipTone, updated };
  const latest = failing[0];
  if (cells.w === 1) return { ...head, children: single(row({ main: latest.workflowName, title: `${latest.workflowName} · ${where(latest)}`, result: "failed", disabled: !externalGithubURL(latest.url), onClick: () => openGithub(latest.url) })) };
  if (cells.h === 1) return { ...head, children: single(row({ main: `${latest.workflowName} · ${where(latest)}`, title: `${latest.workflowName} · ${whereLong(latest)}`, meta: ago(time(latest.createdAt), data.now, t), disabled: !externalGithubURL(latest.url), onClick: () => openGithub(latest.url) })) };
  const list = failing.slice(0, twoLineRowsFit(cells.h)).map((run) => ({
    key: String(run.databaseId),
    node: row({
      main: run.workflowName, sub: `${runWord(run, t)} · ${whereLong(run)} · ${ago(time(run.createdAt), data.now, t)}`, result: "failed",
      title: `${run.workflowName} · ${whereLong(run)}`, disabled: !externalGithubURL(run.url), onClick: () => openGithub(run.url),
    }),
  }));
  return { ...head, children: fitList(list, failing.length, t) };
}

// ---------- ci-history ----------

/** Dots per workflow by width: 8, 10, 12, 15. */
const dotsFor = (w: number) => w <= 2 ? 8 : w === 3 ? 10 : w === 4 ? 12 : 15;

function ciHistoryView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t, data, language } = ctx;
  const name = projectOf(ctx);
  const adminFeed = feedIn(data, branchesPath(data.project));
  const admin = feedOr(ctx, adminFeed, name, ["Branches", "ブランチ"]);
  if ("view" in admin) return admin.view;
  const { repository, defaultBranch } = readBranchAdmin(admin.value.value);
  if (!repository) {
    const summary = data.githubFor(data.project);
    return notOnGithub(ctx, name, summary.state === "setup" ? summary.hint : "");
  }
  const got = feedOr(ctx, feedIn(data, ciRunsPathFrom(data.project, adminFeed)), name, ["CI runs", "CI"], true);
  const branchName = defaultBranch || t("all branches", "全ブランチ");
  const detail = headerDetail(cells, `${name} · ${branchName}`);
  if ("view" in got) return { ...got.view, detail };
  const runs = items(got.value.value).map((item) => item as unknown as GithubRun).filter((run) => run.workflowName && run.createdAt)
    .sort((a, b) => time(a.createdAt) - time(b.createdAt));
  const partial = defaultBranch ? undefined : t("The default branch is unknown; showing all branches.", "既定ブランチが分からないので、全ブランチを出しています。");
  const updated = cells.h >= 2 ? updatedText(got.value.fetchedAt, data.now, t) : undefined;
  if (!runs.length) return { state: "empty", answer: UNKNOWN, answerTone: "muted", answerLabel: t("No CI runs", "CI なし"), detail, partial, updated, message: t(`No CI runs on ${branchName} yet.`, `${branchName} の CI はまだありません。`) };
  const byWorkflow = new Map<string, GithubRun[]>();
  for (const run of runs) byWorkflow.set(run.workflowName, [...(byWorkflow.get(run.workflowName) ?? []), run]);
  const workflows = [...byWorkflow.entries()].sort((a, b) => time(b[1].at(-1)!.createdAt) - time(a[1].at(-1)!.createdAt));
  const last = workflows[0][1].at(-1)!;
  const lastTone = runTone(last);
  const answer = runWord(last, t);
  const answerLabel = t(`Latest CI on ${branchName}: ${last.workflowName} ${answer}`, `${branchName} の最新の CI：${last.workflowName} ${answer}`);
  const chip: ChipTone = lastTone === "failed" ? "failed" : lastTone === "done" ? "done" : lastTone === "running" ? "running" : "neutral";
  const count = cells.h === 2 ? 3 : 6;
  const dots = cells.h === 2 ? Math.min(dotsFor(cells.w), 10) : dotsFor(cells.w);
  const dot = (run: GithubRun) => ({ key: String(run.databaseId), tone: runTone(run), label: `${run.workflowName}: ${runWord(run, t)}, ${new Date(time(run.createdAt)).toLocaleString(language || undefined)}` });
  const strip = ([workflow, list]: [string, GithubRun[]], length: number) => <DotStrip dots={list.slice(-length).map(dot)} label={t(`${workflow}: last ${Math.min(length, list.length)} runs, oldest first`, `${workflow}：直近 ${Math.min(length, list.length)} 回（古い順）`)} />;
  if (cells.h === 1) return { state: "ready", answer: `${last.workflowName} ${answer}`, answerLabel, partial, lead: "line", tone: chip, children: strip(workflows[0], cells.w * 6) };
  return {
    state: "ready", answer, answerLabel, detail, partial, updated, tone: chip, answerNote: last.workflowName,
    children: <ul className="nh-rows nh-signals">{workflows.slice(0, count).map(([workflow, list]) => {
      const latest = list.at(-1)!;
      return <li key={workflow}>
        <button type="button" className="nh-signal-name" title={workflow} disabled={!externalGithubURL(latest.url)} onClick={() => openGithub(latest.url)}>{workflow}</button>
        {strip([workflow, list], dots)}
        <span className="nh-row-meta">{runWord(latest, t)}</span>
      </li>;
    })}</ul>,
  };
}

// ---------- releases ----------

type Release = { tag: string; name: string; at: number; pre: boolean; url: string };

function readReleases(value: unknown): Release[] {
  return items(value).filter((item) => item.isDraft !== true)
    .map((item) => ({ tag: str(item.tagName), name: str(item.name).trim(), at: time(str(item.publishedAt)), pre: item.isPrerelease === true, url: str(item.url) }))
    .filter((release) => release.tag)
    .sort((a, b) => b.at - a.at);
}

function releasesView(ctx: WidgetCtx): WidgetView {
  const gate = projectGate(ctx);
  if (gate) return gate;
  const { cells, t, data, language } = ctx;
  const name = projectOf(ctx);
  const got = feedOr(ctx, feedIn(data, releasesPath(data.project)), name, ["Releases", "リリース"], true);
  if ("view" in got) return got.view;
  const repo = str(obj(got.value.value)?.repo);
  const detail = headerDetail(cells, repo || name);
  const releases = readReleases(got.value.value);
  if (!releases.length) return { state: "empty", answer: UNKNOWN, answerTone: "muted", answerLabel: t("No releases", "リリースなし"), detail, message: t("Nothing has been published yet.", "まだ公開がありません。") };
  const latest = releases[0];
  const subOf = (release: Release) => [day(release.at, language), release.pre ? t("Pre-release", "プレリリース") : ""].filter(Boolean).join(" · ");
  const head = {
    state: "ready" as const, answer: latest.tag, answerLabel: t(`Latest release ${latest.tag}, published ${day(latest.at, language)}`, `最新のリリース ${latest.tag}（${day(latest.at, language)} 公開）`), detail, tone: "neutral" as ChipTone,
    updated: cells.h >= 2 ? updatedText(got.value.fetchedAt, data.now, t) : undefined,
  };
  const releaseRow = (release: Release, main: string) => row({ main, sub: subOf(release), title: release.name ? `${release.tag} ${release.name}` : release.tag, disabled: !externalGithubURL(release.url), onClick: () => openGithub(release.url) });
  if (cells.h === 1) return { ...head, children: single(releaseRow(latest, latest.name && latest.name !== latest.tag ? latest.name : latest.tag)) };
  const shown = releases.slice(0, twoLineRowsFit(cells.h));
  return { ...head, children: fitList(shown.map((release) => ({ key: release.tag, node: release === latest ? row({ main: release.name && release.name !== release.tag ? release.name : subOf(release), sub: release.name && release.name !== release.tag ? subOf(release) : undefined, title: release.tag, disabled: !externalGithubURL(release.url), onClick: () => openGithub(release.url) }) : releaseRow(release, release.name && release.name !== release.tag ? `${release.tag} ${release.name}` : release.tag) })), shown.length, t) };
}

// ---------- registry ----------

const projectFeeds = (paths: (project: string) => string[]) => ({ project }: FeedContext) => project ? paths(project).filter(Boolean) : [];

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "uncommitted-files": { view: uncommittedView },
  "changed-lines": { view: changedLinesView },
  "branch-sync": { view: branchSyncView, feeds: projectFeeds((project) => [statusPath(project), branchesPath(project)]) },
  "recent-commits": { view: recentCommitsView, feeds: projectFeeds((project) => [historyPath(project)]) },
  "open-prs": { view: openPrsView },
  "failing-checks": { view: failingChecksView, feeds: projectFeeds((project) => [branchesPath(project)]) },
  "ci-history": {
    view: ciHistoryView,
    feeds: (ctx) => ctx.project ? [branchesPath(ctx.project), ciRunsPathFrom(ctx.project, readFeed(ctx.feeds, branchesPath(ctx.project)))].filter(Boolean) : [],
  },
  "releases": { view: releasesView, feeds: projectFeeds((project) => [releasesPath(project)]) },
};
