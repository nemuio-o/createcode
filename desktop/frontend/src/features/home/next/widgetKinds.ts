import {
  Activity, ArchiveRestore, CalendarCheck, CalendarClock, ChartBar, ChartColumn, ChartGantt, ChartNoAxesColumn, ChartPie, CircleX, ClockAlert,
  FileDiff, FolderKanban, GitBranch, GitCommitHorizontal, GitPullRequest, HardDrive, History, Hourglass, Inbox, ListChecks, ListTodo,
  Newspaper, Pin, Play, Plug, StickyNote, Tag, TriangleAlert, Diff, type LucideIcon,
} from "lucide-react";
import { clampCells, MAX_COLUMNS, type Cells } from "./gridLayout";
import type { Family } from "./widgetTypes";

export type WidgetKindId =
  // Decisions
  | "approvals" | "decision-wait" | "needs-check"
  // Runs
  | "running" | "run-silence" | "scheduled" | "results" | "outcome-mix" | "resume" | "activity" | "timeline"
  // Code
  | "uncommitted-files" | "changed-lines" | "branch-sync" | "recent-commits" | "open-prs" | "failing-checks" | "ci-history" | "releases"
  // Workspace
  | "projects" | "pinned" | "connections" | "storage-room" | "restore-points" | "usage-daily" | "usage-by-model"
  // Personal
  | "todos" | "week-progress" | "note" | "news";

type Text = { en: string; ja: string };

export type WidgetKind = {
  id: WidgetKindId;
  family: Family;
  /**
   * The smallest size that still answers the widget's question in words that can be read:
   * one cell only for a single short figure, two columns for a one-line name, three for a name with its reason beside it.
   */
  min: Cells;
  max: Cells;
  /** Default size when added from the gallery. */
  size: Cells;
  icon: LucideIcon;
  name: Text;
  /** Gallery line; starts with a verb. */
  description: Text;
  /** Reads one project (entry setting, else the Home's changes project). */
  projectScoped?: boolean;
  /** Disallows a 1-column shape taller than one row (code family rule). */
  noNarrowTall?: boolean;
};

export const FAMILIES: readonly { id: Family; name: Text }[] = [
  { id: "decisions", name: { en: "Decisions", ja: "判断" } },
  { id: "runs", name: { en: "Runs", ja: "実行" } },
  { id: "code", name: { en: "Code", ja: "コード" } },
  { id: "workspace", name: { en: "Workspace", ja: "作業場所" } },
  { id: "personal", name: { en: "Personal", ja: "個人" } },
];

const c = (w: number, h: number): Cells => ({ w, h });

export const WIDGET_KINDS: readonly WidgetKind[] = [
  // Decisions
  { id: "approvals", family: "decisions", min: c(3, 2), max: c(6, 4), size: c(3, 2), icon: Inbox,
    name: { en: "Waiting for you", ja: "判断待ち" },
    description: { en: "Lists the approvals and questions waiting for your decision.", ja: "判断を待っている承認と質問を並べます。" } },
  { id: "decision-wait", family: "decisions", min: c(1, 1), max: c(6, 4), size: c(2, 2), icon: Hourglass,
    name: { en: "Wait time", ja: "待ち時間" },
    description: { en: "Shows how long each decision has waited, against its time limit.", ja: "判断待ちがそれぞれ許された時間のうちどれだけ待っているかを示します。" } },
  { id: "needs-check", family: "decisions", min: c(3, 2), max: c(6, 4), size: c(3, 2), icon: TriangleAlert,
    name: { en: "Needs checking", ja: "確認が必要" },
    description: { en: "Lists failed or interrupted runs you have not marked as checked.", ja: "失敗・中断したまま確認していない実行を並べます。" } },
  // Runs
  { id: "running", family: "runs", min: c(2, 2), max: c(4, 3), size: c(3, 2), icon: Play, projectScoped: true,
    name: { en: "Running", ja: "実行中" },
    description: { en: "Lists the runs in progress and the ones queued.", ja: "動いている実行と順番待ちの実行を並べます。" } },
  { id: "run-silence", family: "runs", min: c(2, 1), max: c(3, 3), size: c(2, 2), icon: ClockAlert,
    name: { en: "No recent update", ja: "更新の止まった実行" },
    description: { en: "Shows how long each running run has gone without an update.", ja: "動いている実行がどれだけ記録を更新していないかを示します。" } },
  { id: "scheduled", family: "runs", min: c(2, 1), max: c(4, 3), size: c(2, 2), icon: CalendarClock,
    name: { en: "Scheduled", ja: "予定された実行" },
    description: { en: "Lists the runs scheduled next and when they start.", ja: "次に動く予定の実行とその時刻を並べます。" } },
  { id: "results", family: "runs", min: c(2, 2), max: c(4, 4), size: c(3, 2), icon: ListChecks, projectScoped: true,
    name: { en: "Recent results", ja: "最近の結果" },
    description: { en: "Lists recently finished runs and how each one ended.", ja: "最近終わった実行とそれぞれの終わり方を並べます。" } },
  { id: "outcome-mix", family: "runs", min: c(1, 1), max: c(4, 3), size: c(2, 2), icon: ChartPie,
    name: { en: "Outcome mix", ja: "結果の割合" },
    description: { en: "Shows how many runs in the last 24 hours finished, failed or stopped.", ja: "この 24 時間に終わった実行の完了・失敗・止めたの割合を示します。" } },
  { id: "resume", family: "runs", min: c(2, 2), max: c(4, 4), size: c(3, 2), icon: History,
    name: { en: "Pick up", ja: "続きから" },
    description: { en: "Lists the idle threads you touched last, to pick one up again.", ja: "止まっているスレッドを最後に触った順に並べます。" } },
  { id: "activity", family: "runs", min: c(1, 1), max: c(6, 4), size: c(3, 2), icon: ChartColumn,
    name: { en: "Runs started", ja: "始めた実行の数" },
    description: { en: "Counts the runs started per day.", ja: "1 日ごとに始めた実行の数を数えます。" } },
  { id: "timeline", family: "runs", min: c(3, 1), max: c(6, 4), size: c(4, 2), icon: ChartGantt, projectScoped: true,
    name: { en: "Run timeline", ja: "実行の時間帯" },
    description: { en: "Draws when runs were active in each project over the last hours.", ja: "この数時間、どのプロジェクトでいつ実行が動いていたかを描きます。" } },
  // Code
  { id: "uncommitted-files", family: "code", min: c(2, 1), max: c(4, 4), size: c(2, 1), icon: FileDiff, projectScoped: true, noNarrowTall: true,
    name: { en: "Uncommitted files", ja: "コミット前のファイル" },
    description: { en: "Lists the files changed in a project but not committed.", ja: "プロジェクトでまだコミットしていないファイルを並べます。" } },
  { id: "changed-lines", family: "code", min: c(3, 2), max: c(6, 4), size: c(3, 2), icon: Diff, projectScoped: true, noNarrowTall: true,
    name: { en: "Changed lines", ja: "変更の行数" },
    description: { en: "Shows how many lines each uncommitted file adds and removes.", ja: "コミット前の変更がファイルごとに何行かを示します。" } },
  { id: "branch-sync", family: "code", min: c(2, 1), max: c(4, 4), size: c(2, 2), icon: GitBranch, projectScoped: true, noNarrowTall: true,
    name: { en: "Branch sync", ja: "ブランチの遅れ" },
    description: { en: "Shows which branches are behind or ahead of their upstream.", ja: "upstream より遅れている・未送信のブランチを示します。" } },
  { id: "recent-commits", family: "code", min: c(3, 2), max: c(4, 4), size: c(3, 2), icon: GitCommitHorizontal, projectScoped: true, noNarrowTall: true,
    name: { en: "Recent commits", ja: "最近のコミット" },
    description: { en: "Lists the latest commits in a project.", ja: "プロジェクトに最近入ったコミットを並べます。" } },
  { id: "open-prs", family: "code", min: c(3, 2), max: c(4, 4), size: c(3, 2), icon: GitPullRequest, projectScoped: true, noNarrowTall: true,
    name: { en: "Open pull requests", ja: "開いている PR" },
    description: { en: "Lists the open pull requests of a repository.", ja: "リポジトリで開いている PR を並べます。" } },
  { id: "failing-checks", family: "code", min: c(2, 1), max: c(4, 4), size: c(2, 1), icon: CircleX, projectScoped: true, noNarrowTall: true,
    name: { en: "Failing CI", ja: "失敗している CI" },
    description: { en: "Lists the GitHub Actions runs that are still failing.", ja: "失敗したままの CI（GitHub Actions）を並べます。" } },
  { id: "ci-history", family: "code", min: c(3, 1), max: c(6, 3), size: c(3, 2), icon: Activity, projectScoped: true, noNarrowTall: true,
    name: { en: "CI history", ja: "CI の推移" },
    description: { en: "Plots recent CI results on the default branch.", ja: "既定ブランチの最近の CI の結果を並べて描きます。" } },
  { id: "releases", family: "code", min: c(2, 1), max: c(3, 3), size: c(2, 2), icon: Tag, projectScoped: true, noNarrowTall: true,
    name: { en: "Releases", ja: "リリース" },
    description: { en: "Lists the versions a repository published lately.", ja: "リポジトリで最近公開した版を並べます。" } },
  // Workspace
  { id: "projects", family: "workspace", min: c(2, 2), max: c(6, 4), size: c(2, 3), icon: FolderKanban,
    name: { en: "Projects", ja: "プロジェクト" },
    description: { en: "Ranks projects by what needs you first.", ja: "先に手を入れるべき順にプロジェクトを並べます。" } },
  { id: "pinned", family: "workspace", min: c(2, 1), max: c(3, 4), size: c(2, 2), icon: Pin,
    name: { en: "Pinned", ja: "固定したもの" },
    description: { en: "Opens your pinned threads and projects while the sidebar is closed.", ja: "サイドバーを閉じている時に、固定したスレッドとプロジェクトを開きます。" } },
  { id: "connections", family: "workspace", min: c(2, 1), max: c(4, 4), size: c(2, 2), icon: Plug,
    name: { en: "Connections", ja: "つながり" },
    description: { en: "Checks the server, diagnostics and MCP servers.", ja: "サーバー・点検項目・MCP が動いているかを確かめます。" } },
  { id: "storage-room", family: "workspace", min: c(1, 1), max: c(4, 4), size: c(3, 2), icon: HardDrive,
    name: { en: "Disk space", ja: "空き容量" },
    description: { en: "Shows how much room is left on the data disk.", ja: "データを置くディスクの空きを示します。" } },
  { id: "restore-points", family: "workspace", min: c(3, 2), max: c(4, 4), size: c(3, 2), icon: ArchiveRestore,
    name: { en: "Restore points", ja: "戻れる地点" },
    description: { en: "Lists recent threads whose file changes can be undone.", ja: "ファイルを戻せる最近のスレッドを並べます。" } },
  { id: "usage-daily", family: "workspace", min: c(1, 1), max: c(6, 4), size: c(3, 2), icon: ChartNoAxesColumn,
    name: { en: "Daily usage", ja: "日ごとの使用量" },
    description: { en: "Counts the tokens used per day.", ja: "1 日ごとに使ったトークンを数えます。" } },
  { id: "usage-by-model", family: "workspace", min: c(2, 1), max: c(4, 3), size: c(2, 2), icon: ChartBar,
    name: { en: "Usage by model", ja: "モデル別の使用量" },
    description: { en: "Splits the last 30 days of tokens by model.", ja: "直近 30 日のトークンをモデルごとに分けます。" } },
  // Personal
  { id: "todos", family: "personal", min: c(2, 1), max: c(4, 4), size: c(2, 1), icon: ListTodo,
    name: { en: "To-do", ja: "やること" },
    description: { en: "Keeps your own to-dos, nearest due date first.", ja: "自分のやることを期日の近い順に残します。" } },
  { id: "week-progress", family: "personal", min: c(1, 1), max: c(3, 2), size: c(2, 1), icon: CalendarCheck,
    name: { en: "This week's to-dos", ja: "今週の進み" },
    description: { en: "Counts the to-dos due this week that are done.", ja: "今週が期日のやることのうち済んだ数を数えます。" } },
  { id: "note", family: "personal", min: c(2, 1), max: c(4, 4), size: c(2, 2), icon: StickyNote,
    name: { en: "Note", ja: "メモ" },
    description: { en: "Keeps a free-text note on Home.", ja: "自由に書けるメモを Home に置きます。" } },
  { id: "news", family: "personal", min: c(2, 2), max: c(3, 4), size: c(2, 2), icon: Newspaper,
    name: { en: "News", ja: "ニュース" },
    description: { en: "Lists new articles from the feeds you set.", ja: "設定したフィードの新しい記事を並べます。" } },
];

const BY_ID = new Map(WIDGET_KINDS.map((kind) => [kind.id, kind]));

export function widgetKind(id: string): WidgetKind | undefined {
  return BY_ID.get(id as WidgetKindId);
}

export const isWidgetKindId = (id: unknown): id is WidgetKindId => typeof id === "string" && BY_ID.has(id as WidgetKindId);

/** Clamps a size to what this kind allows (and to the board's columns when given). */
export function clampToKind(kind: WidgetKind, size: Cells, columns = MAX_COLUMNS): Cells {
  const cells = clampCells(size, kind.min, kind.max, columns);
  return kind.noNarrowTall && cells.w === 1 && cells.h > 1 ? { w: 1, h: 1 } : cells;
}

export type HomeSeed = { id: WidgetKindId; size: Cells };

/** First Home: 9 widgets, exactly 8 columns x 5 rows (catalog "Default layout"). */
export const DEFAULT_HOME: readonly HomeSeed[] = [
  { id: "approvals", size: c(3, 2) },
  { id: "decision-wait", size: c(2, 2) },
  { id: "running", size: c(3, 2) },
  { id: "resume", size: c(3, 2) },
  { id: "needs-check", size: c(3, 2) },
  { id: "projects", size: c(2, 3) },
  { id: "uncommitted-files", size: c(2, 1) },
  { id: "todos", size: c(2, 1) },
  { id: "failing-checks", size: c(2, 1) },
];

/** Project view default order, each at its kind's default size. */
export const PROJECT_HOME: readonly HomeSeed[] = (["approvals", "decision-wait", "running", "results", "resume", "uncommitted-files", "recent-commits", "failing-checks", "needs-check"] as const)
  .map((id) => ({ id, size: { ...widgetKind(id)!.size } }));
