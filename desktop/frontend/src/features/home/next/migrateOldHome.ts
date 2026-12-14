import { MAX_WIDGETS } from "./gridLayout";
import { defaultEntries, entryFor, type HomeEntry } from "./homeOrder";
import type { WidgetKindId } from "./widgetKinds";

export const OLD_TO_NEW: Readonly<Record<string, WidgetKindId>> = {
  W01: "approvals", W34: "approvals",
  W02: "running", W20: "running", W50: "running",
  W05: "results", W25: "results", W24: "results",
  W03: "resume", W46: "resume",
  W04: "projects", W14: "projects",
  W09: "uncommitted-files", W27: "uncommitted-files", W28: "uncommitted-files", W23: "uncommitted-files",
  W06: "needs-check",
  W18: "open-prs", W35: "open-prs", W36: "open-prs", W38: "open-prs",
  W08: "todos", W41: "todos", W21: "todos",
  W10: "recent-commits", W37: "recent-commits", W40: "recent-commits",
  W39: "releases",
  W11: "usage-by-model", W17: "usage-by-model", W22: "usage-by-model",
  W15: "connections", W47: "connections", W51: "connections", W12: "connections",
  W19: "restore-points", W52: "restore-points", W49: "restore-points",
  W07: "pinned", W16: "pinned", W42: "pinned",
  W13: "activity", W43: "activity", W31: "activity",
  W44: "todos", W45: "todos",
  "legacy:news": "news",
};

export const MOVED_AWAY: Readonly<Record<string, "conversation" | "workPane" | "settings">> = {
  W29: "conversation", W30: "conversation", W32: "conversation", W33: "conversation",
  W26: "workPane",
  W48: "settings",
};

export const oldLayoutKey = (serverURL: string) => `createcode.home-instances.v4:${serverURL.replace(/\/+$/, "")}:all`;

export type Migration = { entries: HomeEntry[]; moved: Array<"conversation" | "workPane" | "settings">; fromOld: boolean };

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
    if (!id || entries.some((entry) => entry.kind === id) || entries.length >= MAX_WIDGETS) continue;
    entries.push(entryFor(id, entries));
  }
  return { entries: entries.length ? entries : defaultEntries(), moved: [...moved], fromOld: true };
}

