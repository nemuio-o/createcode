// What the user decides about the new Home: the widgets placed, in order, each with its size, view and settings (Home plan 5-2, items plan a).
// Positions are never saved; the grid places widgets from this list every time.
import { MAX_WIDGETS, SIZE_ORDER, type WidgetSize } from "./gridLayout";
import { DEFAULT_ORDER, WIDGET_VIEWS, widgetKind, type WidgetKindId } from "./widgetKinds";

/** Settings one placed widget keeps for itself. */
export type EntrySettings = { project?: string };

/**
 * One placed widget. `uid` names this copy (the first copy of a kind uses the kind's name);
 * `view` is set only when the user chose a view other than the first.
 */
export type HomeEntry = { uid: string; id: WidgetKindId; preferred: WidgetSize; view?: string; settings?: EntrySettings };

/** The most copies of one kind on a Home, so one answer does not fill the screen. */
export const MAX_COPIES = 3;

/** Kinds that can be narrowed to one project. */
export const PROJECT_KINDS: ReadonlySet<WidgetKindId> = new Set<WidgetKindId>(["running", "results", "changes", "github", "commits", "timeline"]);

export const homeOrderKey = (serverURL: string) => `createcode.home-next.v1:${serverURL.replace(/\/+$/, "")}`;

/** A uid not used yet: the kind's name for the first copy, then the kind with a short random tail. */
export function newUid(id: WidgetKindId, entries: readonly HomeEntry[], random: () => number = Math.random): string {
  const taken = new Set(entries.map((entry) => entry.uid));
  if (!taken.has(id)) return id;
  for (;;) {
    const uid = `${id}-${Math.floor(random() * 0x100000000).toString(36).padStart(7, "0").slice(-6)}`;
    if (!taken.has(uid)) return uid;
  }
}

export function entryFor(id: WidgetKindId, entries: readonly HomeEntry[] = []): HomeEntry {
  return { uid: newUid(id, entries), id, preferred: widgetKind(id)!.preferred };
}

export function entriesFor(ids: readonly WidgetKindId[]): HomeEntry[] {
  return ids.reduce<HomeEntry[]>((list, id) => [...list, entryFor(id, list)], []);
}

export function defaultEntries(): HomeEntry[] {
  return entriesFor(DEFAULT_ORDER);
}

export const copiesOf = (entries: readonly HomeEntry[], id: WidgetKindId) => entries.filter((entry) => entry.id === id).length;

function cleanView(id: WidgetKindId, view: unknown) {
  const views = WIDGET_VIEWS[id];
  return typeof view === "string" && views && views.slice(1).some((option) => option.id === view) ? view : undefined;
}

function cleanSettings(id: WidgetKindId, settings: unknown): EntrySettings | undefined {
  const project = (settings as { project?: unknown } | null | undefined)?.project;
  return PROJECT_KINDS.has(id) && typeof project === "string" && project.trim() ? { project } : undefined;
}

/**
 * Reads a saved list (version 1 or 2); drops unknown kinds, repeated uids and copies past the limit, keeps at most 9.
 * Version 1 had one widget per kind, so each becomes a copy whose uid is the kind's name.
 * Returns undefined when nothing valid is saved.
 */
export function parseEntries(raw: string | null): HomeEntry[] | undefined {
  if (raw === null) return undefined;
  let saved: unknown;
  try { saved = JSON.parse(raw); } catch { return undefined; }
  const version = (saved as { version?: number })?.version;
  const items = version === 1 || version === 2 ? (saved as { items?: unknown }).items : undefined;
  if (!Array.isArray(items)) return undefined;
  const entries: HomeEntry[] = [];
  for (const item of items) {
    const value = item as { uid?: unknown; id?: unknown; kind?: unknown; preferred?: unknown; size?: unknown; view?: unknown; settings?: unknown } | null;
    const kind = version === 2 ? value?.kind : value?.id;
    const size = version === 2 ? value?.size : value?.preferred;
    if (typeof kind !== "string" || !widgetKind(kind)) continue;
    const id = kind as WidgetKindId;
    if (version === 1 && entries.some((entry) => entry.id === id)) continue;
    if (copiesOf(entries, id) >= MAX_COPIES) continue;
    const uid = version === 2 && typeof value?.uid === "string" && value.uid ? value.uid : newUid(id, entries);
    if (entries.some((entry) => entry.uid === uid)) continue;
    const entry: HomeEntry = { uid, id, preferred: SIZE_ORDER.includes(size as WidgetSize) ? size as WidgetSize : widgetKind(id)!.preferred };
    const view = cleanView(id, value?.view);
    if (view) entry.view = view;
    const settings = version === 2 ? cleanSettings(id, value?.settings) : undefined;
    if (settings) entry.settings = settings;
    entries.push(entry);
  }
  return entries.slice(0, MAX_WIDGETS);
}

export function serializeEntries(entries: readonly HomeEntry[]) {
  return JSON.stringify({
    version: 2,
    items: entries.map(({ uid, id, preferred, view, settings }) => ({ uid, kind: id, size: preferred, ...(view ? { view } : {}), ...(settings?.project ? { settings: { project: settings.project } } : {}) })),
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

export function resizeEntry(entries: readonly HomeEntry[], uid: string, preferred: WidgetSize): HomeEntry[] {
  return entries.map((entry) => entry.uid === uid ? { ...entry, preferred } : entry);
}

/** Chooses how a widget is shown; the first view is stored as no view. */
export function setEntryView(entries: readonly HomeEntry[], uid: string, view: string): HomeEntry[] {
  return entries.map((entry) => {
    if (entry.uid !== uid) return entry;
    const views = WIDGET_VIEWS[entry.id];
    if (!views || !views.some((option) => option.id === view)) return entry;
    const { view: _old, ...rest } = entry;
    return view === views[0].id ? rest : { ...rest, view };
  });
}

/** Narrows one widget to a project, or back to every project with an empty path. */
export function setEntryProject(entries: readonly HomeEntry[], uid: string, project: string): HomeEntry[] {
  return entries.map((entry) => {
    if (entry.uid !== uid || !PROJECT_KINDS.has(entry.id)) return entry;
    const { settings: _old, ...rest } = entry;
    return project ? { ...rest, settings: { project } } : rest;
  });
}

/** Why a kind cannot get another copy, or undefined when it can. */
export function cannotAdd(entries: readonly HomeEntry[], id: WidgetKindId): "full" | "copies" | undefined {
  if (copiesOf(entries, id) >= MAX_COPIES) return "copies";
  if (entries.length >= MAX_WIDGETS) return "full";
  return undefined;
}

/** Adds a kind at the end, or in place of the widget `replace` names when the Home is full. */
export function addEntry(entries: readonly HomeEntry[], id: WidgetKindId, replace?: string): HomeEntry[] {
  if (!widgetKind(id)) return [...entries];
  const others = replace ? entries.filter((entry) => entry.uid !== replace) : entries;
  if (copiesOf(others, id) >= MAX_COPIES) return [...entries];
  const added = entryFor(id, others);
  if (replace) return entries.some((entry) => entry.uid === replace) ? entries.map((entry) => entry.uid === replace ? added : entry) : [...entries];
  if (entries.length >= MAX_WIDGETS) return [...entries];
  // The title row belongs on top; everything else goes at the end.
  return id === "title" ? [added, ...entries] : [...entries, added];
}

/** Puts a copy (same kind, size, view and settings) right after the widget. */
export function duplicateEntry(entries: readonly HomeEntry[], uid: string): HomeEntry[] {
  const index = entries.findIndex((entry) => entry.uid === uid);
  if (index < 0 || cannotAdd(entries, entries[index].id)) return [...entries];
  const source = entries[index];
  const copy: HomeEntry = { ...source, uid: newUid(source.id, entries), ...(source.settings ? { settings: { ...source.settings } } : {}) };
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
  if (entries.some((entry) => entry.uid === removed.entry.uid) || cannotAdd(entries, removed.entry.id)) return [...entries];
  const next = [...entries];
  next.splice(Math.min(removed.index, next.length), 0, removed.entry);
  return next;
}
