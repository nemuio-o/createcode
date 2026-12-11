// The widget kinds of the new Home (docs/createcode-home-widget-spec-2026-12.md).
import type { SizeCells, WidgetSize } from "./gridLayout";

export type WidgetKindId =
  | "approvals" | "running" | "results" | "resume" | "projects" | "changes" | "notifications" | "github" | "notes"
  | "commits" | "releases" | "usage" | "connections" | "restore" | "shortcuts" | "activity" | "plans" | "news"
  | "title" | "timeline";

export type WidgetKind = {
  id: WidgetKindId;
  /** Placed on a new Home; the others can be added. */
  default: boolean;
  cells: SizeCells;
  preferred: WidgetSize;
  name: { en: string; ja: string };
  question: { en: string; ja: string };
  /** Ways to show it; the first is the default (chart views plan section 3). */
  views?: readonly WidgetViewOption[];
};

export type WidgetViewOption = { id: string; name: { en: string; ja: string } };

/** The views each kind offers. Kinds not listed have one view. */
export const WIDGET_VIEWS: Partial<Record<WidgetKindId, readonly WidgetViewOption[]>> = {
  approvals: [{ id: "list", name: { en: "List", ja: "一覧" } }, { id: "ages", name: { en: "Wait time", ja: "待ち時間" } }],
  results: [{ id: "list", name: { en: "List", ja: "一覧" } }, { id: "share", name: { en: "Share", ja: "割合" } }],
  github: [{ id: "list", name: { en: "List", ja: "一覧" } }, { id: "signals", name: { en: "CI history", ja: "CI の並び" } }],
  changes: [{ id: "list", name: { en: "List", ja: "一覧" } }, { id: "lines", name: { en: "Lines", ja: "行数" } }],
  usage: [{ id: "total", name: { en: "Total", ja: "合計" } }, { id: "daily", name: { en: "Daily", ja: "日ごと" } }],
  activity: [{ id: "week", name: { en: "7 days", ja: "7 日" } }, { id: "today", name: { en: "Today", ja: "今日" } }],
  timeline: [{ id: "6h", name: { en: "6 hours", ja: "6 時間" } }, { id: "24h", name: { en: "24 hours", ja: "24 時間" } }],
};

/** The view to use: the saved one when the kind offers it, else its first view. */
export function viewFor(id: WidgetKindId, saved?: string): string | undefined {
  const views = WIDGET_VIEWS[id];
  if (!views) return undefined;
  return views.some((view) => view.id === saved) ? saved : views[0].id;
}

const wide: SizeCells = { small: [2, 1], medium: [4, 2], large: [6, 3] };
const narrow: SizeCells = { small: [2, 1], medium: [3, 2], large: [4, 3] };

export const WIDGET_KINDS: readonly WidgetKind[] = [
  { id: "approvals", default: true, cells: wide, preferred: "medium", name: { en: "Waiting for you", ja: "判断待ち" }, question: { en: "What is waiting for your decision, and which is oldest?", ja: "今、自分の判断を待っているものは何件で、どれが古いか" } },
  { id: "running", default: true, cells: wide, preferred: "medium", name: { en: "Running", ja: "実行中" }, question: { en: "What is running, and what runs next?", ja: "何が動いていて、次に何が動くか" } },
  { id: "results", default: true, cells: narrow, preferred: "medium", name: { en: "Recent results", ja: "最近の結果" }, question: { en: "What finished, and what failed?", ja: "何が終わり、何が失敗したか" } },
  { id: "resume", default: true, cells: narrow, preferred: "medium", name: { en: "Pick up", ja: "続きから" }, question: { en: "Where do you pick up again?", ja: "どこから再開するか" } },
  { id: "projects", default: true, cells: wide, preferred: "medium", name: { en: "Projects", ja: "プロジェクト" }, question: { en: "How is each project doing?", ja: "各プロジェクトは今どうなっているか" } },
  { id: "changes", default: true, cells: { small: [2, 1], medium: [3, 2], large: [6, 4] }, preferred: "medium", name: { en: "Changes", ja: "変更" }, question: { en: "What is changed but not committed?", ja: "まだコミットしていない変更は何か" } },
  { id: "notifications", default: true, cells: narrow, preferred: "medium", name: { en: "Notifications", ja: "通知" }, question: { en: "What happened that you should know?", ja: "知っておくべき出来事は何か" } },
  { id: "github", default: true, cells: wide, preferred: "medium", name: { en: "GitHub", ja: "GitHub" }, question: { en: "Which PRs, checks or reviews are stuck?", ja: "PR・CI・レビューで止まっているものは何か" } },
  { id: "notes", default: true, cells: narrow, preferred: "medium", name: { en: "Notes", ja: "メモ" }, question: { en: "What to do today, and what to remember?", ja: "今日やること・覚えておくこと" } },
  { id: "commits", default: false, cells: narrow, preferred: "medium", name: { en: "Commits and branches", ja: "コミットとブランチ" }, question: { en: "What went in lately, and which branch is behind?", ja: "最近何を入れ、どのブランチが遅れているか" } },
  { id: "releases", default: false, cells: narrow, preferred: "medium", name: { en: "Releases", ja: "リリース" }, question: { en: "What was published lately, and how often?", ja: "最近の公開と、その間隔" } },
  { id: "usage", default: false, cells: narrow, preferred: "medium", name: { en: "Usage", ja: "使用量" }, question: { en: "How much model and context did you use?", ja: "モデルとコンテキストをどれだけ使ったか" } },
  { id: "connections", default: false, cells: narrow, preferred: "medium", name: { en: "Connections", ja: "つながり" }, question: { en: "Are the server, MCP, terminals and services working?", ja: "サーバー・MCP・端末・接続先は動いているか" } },
  { id: "restore", default: false, cells: narrow, preferred: "medium", name: { en: "Save and restore", ja: "保存と復元" }, question: { en: "Can you go back, and is there room?", ja: "戻れる地点とバックアップはあるか、容量は足りるか" } },
  { id: "shortcuts", default: false, cells: narrow, preferred: "medium", name: { en: "Shortcuts", ja: "よく使う操作" }, question: { en: "What do you want to open quickly?", ja: "すぐ開きたいもの" } },
  { id: "activity", default: false, cells: narrow, preferred: "medium", name: { en: "Activity", ja: "作業の記録" }, question: { en: "When and how much did things run?", ja: "いつ、どれだけ動かしたか" } },
  { id: "plans", default: false, cells: narrow, preferred: "medium", name: { en: "Plans and goals", ja: "予定と目標" }, question: { en: "What is planned this week, and how far is the goal?", ja: "今週の予定と目標までの距離" } },
  // One row across the board: the Home heading, live updates and refresh (what sat above the old Home).
  { id: "title", default: false, cells: { small: [2, 1], medium: [6, 1], large: [12, 1] }, preferred: "large", name: { en: "Home title", ja: "見出し" }, question: { en: "Which screen is this, and is it up to date?", ja: "どの画面で、最新の状態か" } },
  { id: "timeline", default: false, cells: wide, preferred: "medium", name: { en: "Run timeline", ja: "実行の時間帯" }, question: { en: "Over the last 6 or 24 hours, what ran in which project, and does anything look stuck?", ja: "この 6 時間・24 時間で、どのプロジェクトで何が動き、止まっていそうなものはあるか" } },
  { id: "news", default: false, cells: narrow, preferred: "medium", name: { en: "News", ja: "ニュース" }, question: { en: "What is new in the tools you use?", ja: "使っている道具の新しい知らせは何か" } },
];

export const DEFAULT_ORDER: readonly WidgetKindId[] = WIDGET_KINDS.filter((kind) => kind.default).map((kind) => kind.id);

export function widgetKind(id: string): WidgetKind | undefined {
  return WIDGET_KINDS.find((kind) => kind.id === id);
}
