/*
 * Pure helpers for the phase-4 settings screens: /api/v1/settings behaviour
 * values, handover files, memory, folder modes, and the search connection
 * check. Everything here is free of React and network so it can be unit tested
 * with node:test.
 */

export const FOLDER_MODE_VALUES = ["ask", "plan", "build", "architect"] as const;
export type FolderModeValue = (typeof FOLDER_MODE_VALUES)[number];

export type BehaviourSettings = {
  desktopControl: boolean;
  desktopAllowedApps: string[];
  keepAwake: boolean;
  editorCommand: string;
  handoverFiles: string[];
  folderModes: Record<string, string>;
  searxngURL: string;
};

export const emptyBehaviourSettings: BehaviourSettings = {
  desktopControl: false,
  desktopAllowedApps: [],
  keepAwake: false,
  editorCommand: "",
  handoverFiles: [],
  folderModes: {},
  searxngURL: "",
};

const invalidSettings = "The server returned invalid behaviour settings.";

function readBoolean(raw: Record<string, unknown>, key: string): boolean {
  const value = raw[key];
  if (value === undefined || value === null) return false;
  if (typeof value !== "boolean") throw new Error(invalidSettings);
  return value;
}

function readString(raw: Record<string, unknown>, key: string): string {
  const value = raw[key];
  if (value === undefined || value === null) return "";
  if (typeof value !== "string") throw new Error(invalidSettings);
  return value;
}

function readStringList(raw: Record<string, unknown>, key: string): string[] {
  const value = raw[key];
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || value.some((item) => typeof item !== "string")) throw new Error(invalidSettings);
  return value as string[];
}

function readFolderModes(raw: Record<string, unknown>): Record<string, string> {
  const value = raw.folderModes;
  if (value === undefined || value === null) return {};
  if (typeof value !== "object" || Array.isArray(value)) throw new Error(invalidSettings);
  const out: Record<string, string> = {};
  for (const [folder, mode] of Object.entries(value as Record<string, unknown>)) {
    if (typeof mode !== "string") throw new Error(invalidSettings);
    out[folder] = mode;
  }
  return out;
}

/** Parses the behaviour fields of GET /api/v1/settings. */
export function parseBehaviourSettings(value: unknown): BehaviourSettings {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error(invalidSettings);
  const raw = value as Record<string, unknown>;
  return {
    desktopControl: readBoolean(raw, "desktopControl"),
    desktopAllowedApps: readStringList(raw, "desktopAllowedApps"),
    keepAwake: readBoolean(raw, "keepAwake"),
    editorCommand: readString(raw, "editorCommand"),
    handoverFiles: readStringList(raw, "handoverFiles"),
    folderModes: readFolderModes(raw),
    searxngURL: readString(raw, "searxngURL"),
  };
}

/** GET/PUT /api/v1/settings, scoped to a workspace when one is known. */
export function settingsPath(cwd: string): string {
  const trimmed = cwd.trim();
  return trimmed ? `/settings?cwd=${encodeURIComponent(trimmed)}` : "/settings";
}

/** Case-insensitive header lookup for the bridge's plain header map. */
export function headerValue(headers: Record<string, string>, wanted: string): string {
  return Object.entries(headers || {}).find(([name]) => name.toLowerCase() === wanted.toLowerCase())?.[1] || "";
}

/** Reads the project memory file body ({"text": ...}). */
export function memoryText(value: unknown): string {
  if (!value || typeof value !== "object") return "";
  const text = (value as { text?: unknown }).text;
  return typeof text === "string" ? text : "";
}

/** The SEARXNG_URL environment variable wins over the stored URL. */
export function searxngEnvironmentOverride(value: unknown): boolean {
  if (!value || typeof value !== "object") return false;
  const raw = value as Record<string, unknown>;
  if (raw.searxngURLFromEnvironment === true) return true;
  if (raw.searxngURLSource === "environment") return true;
  const sources = raw.configSources;
  if (!sources || typeof sources !== "object") return false;
  const map = sources as Record<string, unknown>;
  return ["searxngURL", "searxng.url", "SEARXNG_URL"].some((key) => map[key] === "environment");
}

/** Trims every entry and drops empty ones, keeping the first spelling. */
export function cleanList(values: readonly string[]): string[] {
  const out: string[] = [];
  for (const value of values) {
    const trimmed = value.trim();
    if (!trimmed || out.includes(trimmed)) continue;
    out.push(trimmed);
  }
  return out;
}

/** Adds an empty row; the screen keeps one editable row per entry. */
export function listAdd(values: readonly string[]): string[] {
  return [...values, ""];
}

/** Replaces one row without touching the others. */
export function listUpdate(values: readonly string[], index: number, value: string): string[] {
  if (index < 0 || index >= values.length) return [...values];
  return values.map((item, current) => (current === index ? value : item));
}

/** Removes one row; an out-of-range index is a no-op. */
export function listRemove(values: readonly string[], index: number): string[] {
  if (index < 0 || index >= values.length) return [...values];
  return values.filter((_, current) => current !== index);
}

function sameList(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((item, index) => item === b[index]);
}

function sameFolderModes(a: Record<string, string>, b: Record<string, string>): boolean {
  const aKeys = Object.keys(a).sort();
  const bKeys = Object.keys(b).sort();
  return sameList(aKeys, bKeys) && aKeys.every((key) => a[key] === b[key]);
}

/** Builds the PUT body with only the fields that differ after normalising. */
export function behaviourChanges(current: BehaviourSettings, next: BehaviourSettings): Partial<BehaviourSettings> {
  const out: Partial<BehaviourSettings> = {};
  if (current.desktopControl !== next.desktopControl) out.desktopControl = next.desktopControl;
  if (current.keepAwake !== next.keepAwake) out.keepAwake = next.keepAwake;
  const apps = cleanList(next.desktopAllowedApps);
  if (!sameList(cleanList(current.desktopAllowedApps), apps)) out.desktopAllowedApps = apps;
  if (current.editorCommand.trim() !== next.editorCommand.trim()) out.editorCommand = next.editorCommand.trim();
  const handover = cleanList(next.handoverFiles);
  if (!sameList(cleanList(current.handoverFiles), handover)) out.handoverFiles = handover;
  if (!sameFolderModes(current.folderModes, next.folderModes)) out.folderModes = next.folderModes;
  if (current.searxngURL.trim() !== next.searxngURL.trim()) out.searxngURL = next.searxngURL.trim();
  return out;
}

export function hasChanges(changes: Partial<BehaviourSettings>): boolean {
  return Object.keys(changes).length > 0;
}

export type EditorCommandIssue = "newline" | "metacharacter";

/**
 * The same rules the server applies when saving editorCommand: no newline and
 * no shell metacharacters, so the value cannot chain a second command.
 */
export function editorCommandIssue(value: string): EditorCommandIssue | null {
  if (/[\r\n]/.test(value)) return "newline";
  if (/[;&|><]/.test(value)) return "metacharacter";
  return null;
}

export type UrlIssue = "invalid";

/** An empty value clears the stored URL and is therefore valid. */
export function searxngUrlIssue(value: string): UrlIssue | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    return "invalid";
  }
  if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || !parsed.host) return "invalid";
  return null;
}

export type HandoverFileIssue = "empty" | "not-relative" | "escape";

/** Handover paths must be relative and stay inside the workspace. */
export function handoverFileIssue(value: string): HandoverFileIssue | null {
  const trimmed = value.trim();
  if (!trimmed) return "empty";
  const normal = trimmed.replace(/\\/g, "/");
  if (normal.startsWith("/") || /^[A-Za-z]:/.test(normal)) return "not-relative";
  if (normal.split("/").some((segment) => segment === "..")) return "escape";
  return null;
}

/** Returns the first invalid handover row, if any. */
export function handoverFilesIssue(values: readonly string[]): { row: number; issue: HandoverFileIssue } | null {
  for (let row = 0; row < values.length; row++) {
    const issue = handoverFileIssue(values[row]);
    if (issue) return { row, issue };
  }
  return null;
}

export type FolderModeRow = { folder: string; mode: string };

export function folderModeRows(folderModes: Record<string, string>): FolderModeRow[] {
  return Object.entries(folderModes)
    .map(([folder, mode]) => ({ folder, mode }))
    .sort((a, b) => a.folder.localeCompare(b.folder));
}

export function folderModesFrom(rows: readonly FolderModeRow[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const row of rows) {
    const folder = row.folder.trim();
    if (!folder) continue;
    out[folder] = row.mode;
  }
  return out;
}

export type FolderModeIssue = { row: number; kind: "empty-folder" | "duplicate-folder" | "unknown-mode" };

export function folderModeRowsIssue(rows: readonly FolderModeRow[]): FolderModeIssue | null {
  const seen = new Set<string>();
  for (let row = 0; row < rows.length; row++) {
    const folder = rows[row].folder.trim();
    if (!folder) return { row, kind: "empty-folder" };
    if (!FOLDER_MODE_VALUES.includes(rows[row].mode as FolderModeValue)) return { row, kind: "unknown-mode" };
    const key = folder.toLowerCase().replace(/\\/g, "/");
    if (seen.has(key)) return { row, kind: "duplicate-folder" };
    seen.add(key);
  }
  return null;
}

/** Splits .createcode/memory.md into display lines. */
export function memoryLines(text: string): string[] {
  return text
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
}

export type MemorySuggestion = { text: string; seq: number };

export function memorySuggestions(value: unknown): MemorySuggestion[] {
  const items = value && typeof value === "object" ? (value as { items?: unknown }).items : undefined;
  if (!Array.isArray(items)) return [];
  return items.flatMap((item) => {
    if (!item || typeof item !== "object") return [];
    const raw = item as Record<string, unknown>;
    if (typeof raw.text !== "string" || !raw.text.trim()) return [];
    return [{ text: raw.text.trim(), seq: typeof raw.seq === "number" ? raw.seq : 0 }];
  });
}

export type HandoverEntry = { path: string; exists: boolean; text: string; bytes: number; limited: boolean };

export function handoverEntries(value: unknown): HandoverEntry[] {
  const items = value && typeof value === "object" ? (value as { items?: unknown }).items : undefined;
  if (!Array.isArray(items)) return [];
  return items.flatMap((item) => {
    if (!item || typeof item !== "object") return [];
    const raw = item as Record<string, unknown>;
    if (typeof raw.path !== "string") return [];
    return [{
      path: raw.path,
      exists: raw.exists === true,
      text: typeof raw.text === "string" ? raw.text : "",
      bytes: typeof raw.bytes === "number" ? raw.bytes : 0,
      limited: raw.limited === true,
    }];
  });
}

export type SearchCheckView = { ok: boolean; status: number; count: number; message: string; url: string };

/** Normalises POST /api/v1/search/check {ok,status,results,message,url}. */
export function searchCheckView(value: unknown): SearchCheckView {
  const raw = value && typeof value === "object" ? (value as Record<string, unknown>) : {};
  const results = raw.results;
  const count = typeof results === "number" && Number.isFinite(results)
    ? results
    : Array.isArray(results) ? results.length : 0;
  return {
    ok: raw.ok === true,
    status: typeof raw.status === "number" && Number.isFinite(raw.status) ? raw.status : 0,
    count,
    message: typeof raw.message === "string" ? raw.message : "",
    url: typeof raw.url === "string" ? raw.url : "",
  };
}

/** Picks the first regular file from a /files/tree or /fs/tree page. */
export function firstFileFromTree(value: unknown): string {
  const items = value && typeof value === "object" ? (value as { items?: unknown }).items : undefined;
  if (!Array.isArray(items)) return "";
  for (const item of items) {
    if (!item || typeof item !== "object") continue;
    const raw = item as Record<string, unknown>;
    if (raw.directory === true || raw.type === "dir") continue;
    if (typeof raw.path === "string" && raw.path.trim()) return raw.path.trim();
  }
  return "";
}

export type HandoverDraftView = { markdown: string; title: string };

export function handoverDraftView(value: unknown): HandoverDraftView {
  const raw = value && typeof value === "object" ? (value as Record<string, unknown>) : {};
  return {
    markdown: typeof raw.markdown === "string" ? raw.markdown : "",
    title: typeof raw.title === "string" ? raw.title : "",
  };
}
