export type DetailId = "goal" | "checklist" | "context" | "changes" | "schedule" | "children" | "branch" | "ci" | "usage" | "disk" | "note";

/** tab: the first tab of the work panel. top: kept above the tabs, so files or a diff stay in view below it. */
export type DetailsPlace = "tab" | "top" | "off";

/** height is the share of the work panel the top part takes, in percent. */
export type DetailsPrefs = { place: DetailsPlace; items: DetailId[]; height: number };

export const TOP_HEIGHT = { min: 20, max: 70 } as const;
export const clampTopHeight = (value: number) => Math.round(Math.max(TOP_HEIGHT.min, Math.min(TOP_HEIGHT.max, value)));
/** A lower window has no room for two parts, so the details are a tab there. */
export const TOP_MIN_WINDOW_HEIGHT = 640;

export const DETAIL_ITEMS: readonly { id: DetailId; en: string; ja: string }[] = [
  { id: "goal", en: "Goal", ja: "目標" },
  { id: "checklist", en: "Checklist", ja: "チェックリスト" },
  { id: "context", en: "Context and usage", ja: "文脈と使用量" },
  { id: "changes", en: "Changes", ja: "変更" },
  { id: "schedule", en: "Next scheduled run", ja: "次の予約" },
  { id: "children", en: "Child runs", ja: "子の実行" },
  { id: "branch", en: "Branch and folder", ja: "ブランチと作業フォルダ" },
  { id: "ci", en: "CI results", ja: "CI の結果" },
  { id: "usage", en: "Usage today, all threads", ja: "今日の使用量（全体）" },
  { id: "disk", en: "Disk space", ja: "空き容量" },
  { id: "note", en: "Note", ja: "メモ" },
];

const IDS = new Set<string>(DETAIL_ITEMS.map((item) => item.id));

export const DEFAULT_DETAILS: DetailsPrefs = { place: "tab", items: ["goal", "checklist", "context", "changes", "schedule"], height: 45 };

export function normalizeDetails(saved: unknown): DetailsPrefs {
  if (!saved || typeof saved !== "object" || Array.isArray(saved)) return DEFAULT_DETAILS;
  const value = saved as Record<string, unknown>;
  return {
    place: value.place === "top" || value.place === "off" ? value.place : "tab",
    height: typeof value.height === "number" && Number.isFinite(value.height) ? clampTopHeight(value.height) : DEFAULT_DETAILS.height,
    items: Array.isArray(value.items)
      ? [...new Set(value.items.filter((id): id is DetailId => typeof id === "string" && IDS.has(id)))]
      : DEFAULT_DETAILS.items,
  };
}

export function toggleDetail(items: readonly DetailId[], id: DetailId): DetailId[] {
  return items.includes(id) ? items.filter((item) => item !== id) : [...items, id];
}

/** Puts `id` at `index` of the list without it. */
export function moveDetail(items: readonly DetailId[], id: DetailId, index: number): DetailId[] {
  if (!items.includes(id)) return [...items];
  const rest = items.filter((item) => item !== id);
  rest.splice(Math.max(0, Math.min(rest.length, index)), 0, id);
  return rest;
}

export function detailsPlacement(place: DetailsPlace, windowHeight: number): DetailsPlace {
  return place === "top" && windowHeight < TOP_MIN_WINDOW_HEIGHT ? "tab" : place;
}
