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

export function settingsPath(cwd: string): string {
  const trimmed = cwd.trim();
  return trimmed ? `/settings?cwd=${encodeURIComponent(trimmed)}` : "/settings";
}

export function headerValue(headers: Record<string, string>, wanted: string): string {
  return Object.entries(headers || {}).find(([name]) => name.toLowerCase() === wanted.toLowerCase())?.[1] || "";
}

export function memoryText(value: unknown): string {
  if (!value || typeof value !== "object") return "";
  const text = (value as { text?: unknown }).text;
  return typeof text === "string" ? text : "";
}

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

export function cleanList(values: readonly string[]): string[] {
  const out: string[] = [];
  for (const value of values) {
    const trimmed = value.trim();
    if (!trimmed || out.includes(trimmed)) continue;
    out.push(trimmed);
  }
  return out;
}

export function listAdd(values: readonly string[]): string[] {
  return [...values, ""];
}

export function listUpdate(values: readonly string[], index: number, value: string): string[] {
  if (index < 0 || index >= values.length) return [...values];
  return values.map((item, current) => (current === index ? value : item));
}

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

export function editorCommandIssue(value: string): EditorCommandIssue | null {
  if (/[\r\n]/.test(value)) return "newline";
  if (/[;&|><]/.test(value)) return "metacharacter";
  return null;
}

export type UrlIssue = "invalid";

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

export function handoverFileIssue(value: string): HandoverFileIssue | null {
  const trimmed = value.trim();
  if (!trimmed) return "empty";
  const normal = trimmed.replace(/\\/g, "/");
  if (normal.startsWith("/") || /^[A-Za-z]:/.test(normal)) return "not-relative";
  if (normal.split("/").some((segment) => segment === "..")) return "escape";
  return null;
}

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


export type CustomSearch = {
  url: string;
  format: "searxng" | "brave" | "tavily" | "exa" | "serper" | "json";
  method: "GET" | "POST"; queryParam: string; keyIn: "header" | "query"; keyName: string;
  resultsPath: string; titleField: string; urlField: string; snippetField: string;
};
export type CustomSearchInput = CustomSearch & { name: string; apiKey?: string };
export type SearchService = { id: string; name: string; keyURL: string; keySource: "saved" | "environment" | ""; /** Set for a service the user added. */ custom?: CustomSearch };

const SEARCH_FORMATS = ["searxng", "brave", "tavily", "exa", "serper", "json"] as const;
function parseCustomSearch(value: unknown): CustomSearch | undefined {
  if (!value || typeof value !== "object") return undefined;
  const raw = value as Record<string, unknown>;
  const text = (item: unknown, fallback: string) => (typeof item === "string" && item ? item : fallback);
  return {
    url: text(raw.url, ""), format: SEARCH_FORMATS.find((item) => item === raw.format) ?? "json",
    method: raw.method === "POST" ? "POST" : "GET", queryParam: text(raw.queryParam, "q"),
    keyIn: raw.keyIn === "query" ? "query" : "header", keyName: text(raw.keyName, "Authorization"),
    resultsPath: text(raw.resultsPath, raw.format === "json" ? "." : "results"), titleField: text(raw.titleField, "title"), urlField: text(raw.urlField, "url"), snippetField: text(raw.snippetField, "snippet"),
  };
}

/** Which service web search uses, the ones that take a key, and the SearXNG the server manages. */
export type SearchSetup = {
  provider: string;
  problem: string;
  /** Chosen in these settings; "searxng" when its address is saved and nothing else was chosen. */
  selected: string;
  /** Set when the choice is made outside these settings, so it cannot be changed here. */
  fixedBy: "environment" | "tools" | "";
  services: SearchService[];
  searxng: { runtime: string; /** How it runs, or would run once set up; empty when it cannot run here. */ method: "container" | "native" | ""; canSetUp: boolean; runtimeReady: boolean; managed: boolean; running: boolean; state: "idle" | "working" | "failed"; step: string; error: string };
};

export function parseSearchSetup(value: unknown): SearchSetup {
  const raw = (value ?? {}) as Record<string, unknown>;
  const box = raw.searxng as Record<string, unknown> | undefined;
  if (typeof raw.provider !== "string" || !box || typeof box !== "object") throw new Error("The server returned an invalid web search status.");
  const text = (item: unknown) => (typeof item === "string" ? item : "");
  return {
    provider: raw.provider,
    problem: text(raw.problem),
    selected: text(raw.selected),
    fixedBy: raw.fixedBy === "environment" || raw.fixedBy === "tools" ? raw.fixedBy : "",
    services: (Array.isArray(raw.services) ? raw.services : []).flatMap((item) => {
      const service = (item ?? {}) as Record<string, unknown>;
      if (typeof service.id !== "string" || !service.id) return [];
      return [{ id: service.id, name: text(service.name), custom: parseCustomSearch(service.custom), keyURL: text(service.keyURL), keySource: service.keySource === "saved" || service.keySource === "environment" ? service.keySource : "" as const }];
    }),
    searxng: {
      method: box.method === "container" || box.method === "native" ? box.method : "", canSetUp: box.canSetUp === true,
      runtime: text(box.runtime), runtimeReady: box.runtimeReady === true, managed: box.managed === true, running: box.running === true,
      state: box.state === "working" || box.state === "failed" ? box.state : "idle", step: text(box.step), error: text(box.error),
    },
  };
}
