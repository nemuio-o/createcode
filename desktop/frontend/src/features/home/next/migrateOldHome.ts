// Moves the old Home layout (52 widget types on a free grid) to the new order of 18 kinds (Home plan 7).
import { MAX_WIDGETS } from "./gridLayout";
import { defaultEntries, entryFor, type HomeEntry } from "./homeOrder";
import type { WidgetKindId } from "./widgetKinds";

/** Old type → new kind (Home plan 3-1 and 3-2). */
export const OLD_TO_NEW: Readonly<Record<string, WidgetKindId>> = {
  W01: "approvals", W34: "approvals",
  W02: "running", W20: "running", W50: "running",
  W05: "results", W25: "results", W24: "results",
  W03: "resume", W46: "resume",
  W04: "projects", W14: "projects",
  W09: "changes", W27: "changes", W28: "changes", W23: "changes",
  W06: "notifications",
  W18: "github", W35: "github", W36: "github", W38: "github",
  W08: "notes", W41: "notes", W21: "notes",
  W10: "commits", W37: "commits", W40: "commits",
  W39: "releases",
  W11: "usage", W17: "usage", W22: "usage",
  W15: "connections", W47: "connections", W51: "connections", W12: "connections",
  W19: "restore", W52: "restore", W49: "restore",
  W07: "shortcuts", W16: "shortcuts", W42: "shortcuts",
  W13: "activity", W43: "activity", W31: "activity",
  W44: "plans", W45: "plans",
  "legacy:news": "news",
};

/** Old types taken off Home (Home plan 3-3) and where they are now. */
export const MOVED_AWAY: Readonly<Record<string, "conversation" | "workPane" | "settings">> = {
  W29: "conversation", W30: "conversation", W32: "conversation", W33: "conversation",
  W26: "workPane",
  W48: "settings",
};

export const oldLayoutKey = (serverURL: string) => `createcode.home-instances.v4:${serverURL.replace(/\/+$/, "")}:all`;

export type Migration = { entries: HomeEntry[]; moved: Array<"conversation" | "workPane" | "settings">; fromOld: boolean };

/** Reads the old saved layout left to right, top to bottom; repeats of one kind become one. */
export function migrateOldLayout(raw: string | null): Migration {
  if (!raw) return { entries: defaultEntries(), moved: [], fromOld: false };
  let widgets: unknown;
  try { widgets = (JSON.parse(raw) as { widgets?: unknown })?.widgets; } catch { return { entries: defaultEntries(), moved: [], fromOld: false }; }
  if (!Array.isArray(widgets)) return { entries: defaultEntries(), moved: [], fromOld: false };
  const placed = widgets
    .filter((item): item is { typeId: string; visible?: boolean; position?: { row?: number; column?: number } } => !!item && typeof (item as { typeId?: unknown }).typeId === "string")
    .filter((item) => item.visible !== false)
    .sort((a, b) => (a.position?.row ?? 0) - (b.position?.row ?? 0) || (a.position?.column ?? 0) - (b.position?.column ?? 0));
  const entries: HomeEntry[] = [];
  const moved = new Set<"conversation" | "workPane" | "settings">();
  for (const item of placed) {
    const away = MOVED_AWAY[item.typeId];
    if (away) { moved.add(away); continue; }
    const id = OLD_TO_NEW[item.typeId];
    if (!id || entries.some((entry) => entry.id === id) || entries.length >= MAX_WIDGETS) continue;
    entries.push(entryFor(id, entries));
  }
  return { entries: entries.length ? entries : defaultEntries(), moved: [...moved], fromOld: true };
}
