import { MAX_WIDGETS, type Cells } from "./gridLayout";
import { clampToKind, DEFAULT_HOME, isWidgetKindId, PROJECT_HOME, WIDGET_KINDS, widgetKind, type HomeSeed, type WidgetKindId } from "./widgetKinds";

export type EntrySettings = { project?: string };

/** One widget on Home. Only order and size are saved, never positions. */
/** x / y pin the widget to a cell (column, row); without them it fills the first free space. */
/** `held`: the user put this widget on the holding shelf; it stays there until put back. */
export type HomeEntry = { uid: string; kind: WidgetKindId; w: number; h: number; x?: number; y?: number; held?: true; settings?: EntrySettings };

export const MAX_COPIES = 3;

export const PROJECT_KINDS: ReadonlySet<WidgetKindId> = new Set(WIDGET_KINDS.filter((kind) => kind.projectScoped).map((kind) => kind.id));

export const homeOrderKey = (serverURL: string) => `createcode.home-next.v1:${serverURL.replace(/\/+$/, "")}`;

export const entryCells = (entry: HomeEntry): Cells => ({ w: entry.w, h: entry.h });

export function newUid(kind: WidgetKindId, entries: readonly HomeEntry[], random: () => number = Math.random): string {
  const taken = new Set(entries.map((entry) => entry.uid));
  if (!taken.has(kind)) return kind;
  for (;;) {
    const uid = `${kind}-${Math.floor(random() * 0x100000000).toString(36).padStart(7, "0").slice(-6)}`;
    if (!taken.has(uid)) return uid;
  }
}

function sized(kind: WidgetKindId, size?: Cells): { w: number; h: number } {
  const meta = widgetKind(kind)!;
  const cells = clampToKind(meta, size ?? meta.size);
  return { w: cells.w, h: cells.h };
}

export function entryFor(kind: WidgetKindId, entries: readonly HomeEntry[] = [], size?: Cells): HomeEntry {
  return { uid: newUid(kind, entries), kind, ...sized(kind, size) };
}

export function entriesFor(seeds: readonly HomeSeed[]): HomeEntry[] {
  return seeds.reduce<HomeEntry[]>((list, seed) => [...list, entryFor(seed.id, list, seed.size)], []);
}

export function defaultEntries(): HomeEntry[] {
  return entriesFor(DEFAULT_HOME);
}

export function projectEntries(): HomeEntry[] {
  return entriesFor(PROJECT_HOME);
}

export const copiesOf = (entries: readonly HomeEntry[], kind: WidgetKindId) => entries.filter((entry) => entry.kind === kind).length;

function cleanSettings(kind: WidgetKindId, settings: unknown): EntrySettings | undefined {
  const project = (settings as { project?: unknown } | null | undefined)?.project;
  return PROJECT_KINDS.has(kind) && typeof project === "string" && project.trim() ? { project } : undefined;
}

type OldSize = "small" | "medium" | "large";

/** v1/v2 kind + view to the v3 kind; undefined drops it. */
export function migrateKind(id: string, view?: unknown): WidgetKindId | undefined {
  switch (id) {
    case "approvals": return view === "ages" ? "decision-wait" : "approvals";
    case "results": return view === "share" ? "outcome-mix" : "results";
    case "changes": return view === "lines" ? "changed-lines" : "uncommitted-files";
    case "github": return view === "signals" ? "ci-history" : "open-prs";
    case "usage": return view === "daily" ? "usage-daily" : "usage-by-model";
    case "notes": return "todos";
    case "plans": return "todos";
    case "restore": return "restore-points";
    case "shortcuts": return "pinned";
    case "commits": return "recent-commits";
    case "notifications": return "needs-check";
    case "title": return undefined;
    default: return isWidgetKindId(id) ? id : undefined;
  }
}

/** Old kinds that are dropped when their new kind is already on Home. */
const MERGED = new Set(["plans", "notifications"]);

/** Old small / medium / large to cells of the new kind. */
export function migrateSize(kind: WidgetKindId, size: unknown): Cells {
  const meta = widgetKind(kind)!;
  const old = size as OldSize;
  const wanted = old === "small" ? { w: 2, h: 1 } : old === "large" ? { w: meta.size.w + 2, h: meta.size.h + 1 } : meta.size;
  return clampToKind(meta, wanted);
}

type RawItem = { uid?: unknown; id?: unknown; kind?: unknown; preferred?: unknown; size?: unknown; view?: unknown; settings?: unknown; w?: unknown; h?: unknown; x?: unknown; y?: unknown; held?: unknown } | null;

export function parseEntries(raw: string | null): HomeEntry[] | undefined {
  if (raw === null) return undefined;
  let saved: unknown;
  try { saved = JSON.parse(raw); } catch { return undefined; }
  const version = (saved as { version?: number })?.version;
  const items = version === 1 || version === 2 || version === 3 ? (saved as { items?: unknown }).items : undefined;
  if (!Array.isArray(items)) return undefined;
  const entries: HomeEntry[] = [];
  const seenOld = new Set<string>();
  const seenUid = new Set<string>();
  for (const item of items as RawItem[]) {
    let kind: WidgetKindId | undefined;
    let size: Cells;
    let oldId = "";
    if (version === 3) {
      const saved = item?.kind;
      if (!isWidgetKindId(saved)) continue;
      kind = saved;
      const meta = widgetKind(kind)!;
      size = clampToKind(meta, { w: typeof item?.w === "number" ? item.w : meta.size.w, h: typeof item?.h === "number" ? item.h : meta.size.h });
    } else {
      oldId = String((version === 2 ? item?.kind : item?.id) ?? "");
      if (version === 1 && seenOld.has(oldId)) continue;
      seenOld.add(oldId);
      kind = migrateKind(oldId, item?.view);
      if (!kind) continue;
      if (MERGED.has(oldId) && copiesOf(entries, kind) > 0) continue;
      size = migrateSize(kind, version === 2 ? item?.size : item?.preferred);
    }
    if (copiesOf(entries, kind) >= MAX_COPIES) continue;
    const savedUid = typeof item?.uid === "string" && item.uid ? item.uid : "";
    if (savedUid && seenUid.has(savedUid)) continue;
    if (savedUid) seenUid.add(savedUid);
    const keepUid = version === 3 || (version === 2 && oldId === kind);
    const uid = keepUid && savedUid ? savedUid : newUid(kind, entries);
    if (entries.some((entry) => entry.uid === uid)) continue;
    const entry: HomeEntry = { uid, kind, w: size.w, h: size.h };
    const spot = (value: unknown) => typeof value === "number" && Number.isInteger(value) && value >= 0 && value < 64;
    if (version === 3 && item?.held === true) entry.held = true;
    else if (version === 3 && spot(item?.x) && spot(item?.y)) { entry.x = item!.x as number; entry.y = item!.y as number; }
    const settings = version === 1 ? undefined : cleanSettings(kind, item?.settings);
    if (settings) entry.settings = settings;
    entries.push(entry);
    if (entries.length >= MAX_WIDGETS) break;
  }
  return entries;
}

export function serializeEntries(entries: readonly HomeEntry[]) {
  return JSON.stringify({
    version: 3,
    items: entries.map(({ uid, kind, w, h, x, y, held, settings }) => ({ uid, kind, w, h, ...(held ? { held: true } : x !== undefined && y !== undefined ? { x, y } : {}), ...(settings?.project ? { settings: { project: settings.project } } : {}) })),
  });
}

export function moveEntry(entries: readonly HomeEntry[], from: number, to: number): HomeEntry[] {
  if (from < 0 || from >= entries.length) return [...entries];
  const target = Math.max(0, Math.min(entries.length - 1, to));
  const next = [...entries];
  const [item] = next.splice(from, 1);
  next.splice(target, 0, item);
  return next;
}

/** Sets a widget's size, clamped to its kind's min/max (and the board's columns when given). */
export function resizeEntry(entries: readonly HomeEntry[], uid: string, cells: Cells, columns?: number): HomeEntry[] {
  return entries.map((entry) => {
    if (entry.uid !== uid) return entry;
    const size = clampToKind(widgetKind(entry.kind)!, cells, columns);
    return size.w === entry.w && size.h === entry.h ? entry : { ...entry, w: size.w, h: size.h };
  });
}

/**
 * Saves where every placed widget now sits (cell and size), so the board keeps the arrangement the user made.
 * Widgets that were not placed (in "More widgets") lose their pin and fill free space later.
 */
export function pinEntries(entries: readonly HomeEntry[], placements: readonly { id: string; column: number; row: number; columns: number; rows: number }[]): HomeEntry[] {
  return entries.map((entry) => {
    const at = placements.find((placement) => placement.id === entry.uid);
    if (!at) {
      if (entry.x === undefined && entry.y === undefined) return entry;
      const { x: _x, y: _y, ...rest } = entry;
      return rest;
    }
    const size = clampToKind(widgetKind(entry.kind)!, { w: at.columns, h: at.rows });
    if (entry.x === at.column && entry.y === at.row && entry.w === size.w && entry.h === size.h) return entry;
    return { ...entry, x: at.column, y: at.row, w: size.w, h: size.h };
  });
}

export function setEntryProject(entries: readonly HomeEntry[], uid: string, project: string): HomeEntry[] {
  return entries.map((entry) => {
    if (entry.uid !== uid || !PROJECT_KINDS.has(entry.kind)) return entry;
    const { settings: _old, ...rest } = entry;
    return project ? { ...rest, settings: { project } } : rest;
  });
}

export function cannotAdd(entries: readonly HomeEntry[], kind: WidgetKindId): "full" | "copies" | undefined {
  if (copiesOf(entries, kind) >= MAX_COPIES) return "copies";
  if (entries.length >= MAX_WIDGETS) return "full";
  return undefined;
}

export function addEntry(entries: readonly HomeEntry[], kind: WidgetKindId, replace?: string): HomeEntry[] {
  if (!widgetKind(kind)) return [...entries];
  const others = replace ? entries.filter((entry) => entry.uid !== replace) : entries;
  if (copiesOf(others, kind) >= MAX_COPIES) return [...entries];
  const added = entryFor(kind, others);
  if (replace) return entries.some((entry) => entry.uid === replace) ? entries.map((entry) => entry.uid === replace ? added : entry) : [...entries];
  if (entries.length >= MAX_WIDGETS) return [...entries];
  return [...entries, added];
}

export function duplicateEntry(entries: readonly HomeEntry[], uid: string): HomeEntry[] {
  const index = entries.findIndex((entry) => entry.uid === uid);
  if (index < 0 || cannotAdd(entries, entries[index].kind)) return [...entries];
  const source = entries[index];
  const { x: _x, y: _y, held: _held, ...unpinned } = source;
  // The copy is not pinned: it takes the first free space instead of sitting on the original.
  const copy: HomeEntry = { ...unpinned, uid: newUid(source.kind, entries), ...(source.settings ? { settings: { ...source.settings } } : {}) };
  const next = [...entries];
  next.splice(index + 1, 0, copy);
  return next;
}

export function removeEntry(entries: readonly HomeEntry[], uid: string): { entries: HomeEntry[]; removed?: { entry: HomeEntry; index: number } } {
  const index = entries.findIndex((entry) => entry.uid === uid);
  if (index < 0) return { entries: [...entries] };
  return { entries: entries.filter((entry) => entry.uid !== uid), removed: { entry: entries[index], index } };
}

export function restoreEntry(entries: readonly HomeEntry[], removed: { entry: HomeEntry; index: number }): HomeEntry[] {
  if (entries.some((entry) => entry.uid === removed.entry.uid) || cannotAdd(entries, removed.entry.kind)) return [...entries];
  const next = [...entries];
  next.splice(Math.min(removed.index, next.length), 0, removed.entry);
  return next;
}

/**
 * Saves a finished move, resize or add: placed widgets keep their cell and size and leave the shelf,
 * `shelved` ones go onto the shelf, and the rest are left as they are (a widget out of room keeps its cell).
 */
export function arrangeEntries(entries: readonly HomeEntry[], placements: readonly { id: string; column: number; row: number; columns: number; rows: number }[], shelved: readonly string[] = []): HomeEntry[] {
  return entries.map((entry) => {
    const at = placements.find((placement) => placement.id === entry.uid);
    if (at) {
      const size = clampToKind(widgetKind(entry.kind)!, { w: at.columns, h: at.rows });
      const { held: _held, ...rest } = entry;
      return { ...rest, x: at.column, y: at.row, w: size.w, h: size.h };
    }
    if (shelved.includes(entry.uid)) { const { x: _x, y: _y, ...rest } = entry; return { ...rest, held: true }; }
    // Not placed and not shelved: the window has no room for it now; it keeps its cell for when room comes back.
    return entry;
  });
}

/** Puts one widget on the holding shelf (or takes it off with `held` false, to be placed in the first free space). */
export function holdEntry(entries: readonly HomeEntry[], uid: string, held = true): HomeEntry[] {
  return entries.map((entry) => {
    if (entry.uid !== uid) return entry;
    const { x: _x, y: _y, held: _held, ...rest } = entry;
    return held ? { ...rest, held: true } : rest;
  });
}
