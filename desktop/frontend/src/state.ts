import { currentWindowShape } from "./features/app/windowShape";
export type AppTab =
  | { id: "home"; kind: "home"; groupId?: string }
  | { id: "search"; kind: "search"; groupId?: string; target?: SearchTarget }
  | { id: string; kind: "new"; sectionId: string; groupId?: string }
  | { id: string; kind: "project"; path: string; groupId?: string }
  | { id: string; kind: "session"; sessionId: string; cwd: string; groupId?: string };
export type SearchTarget = { originTabId: string; scope: "all" | "session" | "project"; sessionId?: string; projectPath?: string; notice?: string };
export const SHOW_FILTER_VALUES = ["all", "approval", "error", "running", "unread"] as const;
export type ShowFilterValue = (typeof SHOW_FILTER_VALUES)[number];
export type ShowFilterByServer = Record<string, ShowFilterValue>;
export type Preferences = {
  theme: "system" | "light" | "dark";
  restore: boolean;
  sidebar: boolean;
  workspace: boolean;
  appTabs: AppTab[];
  activeTabId: string;
  homeFilter: string;
  serverURL: string;
  workspaceProject: string;
  workspaceWidth: number;
  todoExpandedBySession: Record<string, boolean>;
  agentsBySession: Record<string, string>;
  /** Wall-clock limit for each run in minutes; 0 follows the server default. */
  runTimeoutMinutes: number;
  sidebarShow: ShowFilterByServer;
  homeShow: ShowFilterByServer;
};
const defaults: Preferences = {
  theme: "system",
  restore: true,
  sidebar: true,
  workspace: true,
  appTabs: [{ id: "home", kind: "home" }],
  activeTabId: "home",
  homeFilter: "In progress",
  serverURL: "http://127.0.0.1:8090",
  workspaceProject: "",
  workspaceWidth: 420,
  todoExpandedBySession: {},
  agentsBySession: {},
  runTimeoutMinutes: 0,
  sidebarShow: {},
  homeShow: {},
};

export const isShowFilter = (value: unknown): value is ShowFilterValue =>
  typeof value === "string" && (SHOW_FILTER_VALUES as readonly string[]).includes(value);
export const normalizeShowFilterServer = (serverURL: string) => serverURL.trim().replace(/\/+$/, "");

function showFilterByServer(value: unknown): ShowFilterByServer {
  if (!value || typeof value !== "object" || Array.isArray(value)) return {};
  return Object.fromEntries(
    Object.entries(value as Record<string, unknown>).filter((entry): entry is [string, ShowFilterValue] => isShowFilter(entry[1])),
  );
}

/** Reads the settings-local show filter for one server, defaulting to "all". */
export function showFilterFor(value: ShowFilterByServer, serverURL: string): ShowFilterValue {
  return value[normalizeShowFilterServer(serverURL)] ?? "all";
}

/** Returns updated settings-local show filters for one server. */
export function withShowFilter(value: ShowFilterByServer, serverURL: string, filter: ShowFilterValue): ShowFilterByServer {
  const key = normalizeShowFilterServer(serverURL);
  return value[key] === filter ? value : { ...value, [key]: filter };
}

const LEGACY_SHOW_FILTERS_PREFIX = "createcode.show-filters.v1::";

function legacyShowFilterKeys(): string[] {
  const keys: string[] = [];
  try {
    for (let index = 0; index < localStorage.length; index += 1) {
      const key = localStorage.key(index);
      if (key && key.startsWith(LEGACY_SHOW_FILTERS_PREFIX)) keys.push(key);
    }
  } catch {
    /* Storage is optional. */
  }
  return keys;
}

/**
 * The pre-common-settings show filters lived in their own per-server key.
 * Each readable value is read once so Home and the sidebar keep their filter,
 * then that key is removed. Settings-local values win, and unreadable data is
 * left untouched.
 */
function migrateLegacyShowFilters(
  sidebarShow: ShowFilterByServer,
  homeShow: ShowFilterByServer,
): { sidebarShow: ShowFilterByServer; homeShow: ShowFilterByServer } {
  let sidebar = sidebarShow;
  let home = homeShow;
  for (const key of legacyShowFilterKeys()) {
    const serverURL = normalizeShowFilterServer(key.slice(LEGACY_SHOW_FILTERS_PREFIX.length));
    if (!serverURL) continue;
    let legacy: { sidebarShow?: unknown; homeShow?: unknown };
    try {
      legacy = JSON.parse(localStorage.getItem(key) || "null") as { sidebarShow?: unknown; homeShow?: unknown };
    } catch {
      continue;
    }
    if (!legacy || typeof legacy !== "object") continue;
    if (!(serverURL in sidebar) && isShowFilter(legacy.sidebarShow)) sidebar = withShowFilter(sidebar, serverURL, legacy.sidebarShow);
    if (!(serverURL in home) && isShowFilter(legacy.homeShow)) home = withShowFilter(home, serverURL, legacy.homeShow);
    try { localStorage.removeItem(key); } catch { /* Storage is optional. */ }
  }
  return { sidebarShow: sidebar, homeShow: home };
}
export function loadPreferences(): Preferences {
  try {
    const saved = JSON.parse(
      localStorage.getItem("createcode.workspace") || "{}",
    );
    const legacyProjects = Array.isArray(saved.projectTabs)
      ? [...new Set(saved.projectTabs.filter((entry: unknown): entry is string => typeof entry === "string" && !!entry))]
      : [];
    const legacySessions = Array.isArray(saved.tabs)
      ? [...new Set(saved.tabs.filter((entry: unknown): entry is string => typeof entry === "string" && !!entry && entry !== "home"))]
      : [];
    const appTabs: AppTab[] = Array.isArray(saved.appTabs)
      ? saved.appTabs.filter((tab: unknown): tab is AppTab => {
          if (!tab || typeof tab !== "object") return false;
          const value = tab as Record<string, unknown>;
          const groupValid = value.groupId === undefined || typeof value.groupId === "string";
          const target = value.target as Record<string, unknown> | undefined;
          const targetValid = target === undefined || (!!target && typeof target === "object" && typeof target.originTabId === "string" && ["all", "session", "project"].includes(String(target.scope)) && (target.sessionId === undefined || typeof target.sessionId === "string") && (target.projectPath === undefined || typeof target.projectPath === "string") && (target.notice === undefined || typeof target.notice === "string"));
          return groupValid && (value.kind === "home" && value.id === "home" ||
            value.kind === "search" && value.id === "search" && targetValid ||
            value.kind === "new" && typeof value.sectionId === "string" && typeof value.id === "string" ||
            value.kind === "project" && typeof value.path === "string" && typeof value.id === "string" ||
            value.kind === "session" && typeof value.sessionId === "string" && typeof value.cwd === "string" && typeof value.id === "string");
        })
      : [
          ...legacyProjects.map((path) => ({ id: `project:${path}`, kind: "project" as const, path })),
          ...legacySessions.map((sessionId) => ({ id: `session:${sessionId}`, kind: "session" as const, sessionId, cwd: "" })),
        ];
    if (!appTabs.some((tab) => tab.id === "home")) appTabs.unshift({ id: "home", kind: "home" });
    const uniqueTabs = appTabs.filter((tab, index, all) => all.findIndex((item) => item.id === tab.id) === index);
    const legacyActive = typeof saved.active === "string" ? saved.active : "home";
    const legacyScope = typeof saved.scope === "string" ? saved.scope : "";
    const activeTabId = uniqueTabs.some((tab) => tab.id === saved.activeTabId)
      ? saved.activeTabId
      : legacyActive !== "home" && uniqueTabs.some((tab) => tab.kind === "session" && tab.sessionId === legacyActive)
        ? `session:${legacyActive}`
        : legacyScope && uniqueTabs.some((tab) => tab.kind === "project" && tab.path === legacyScope)
          ? `project:${legacyScope}`
          : "home";
    const value: Preferences = {
      workspaceProject:
        typeof saved.workspaceProject === "string"
          ? saved.workspaceProject
          : "",
      workspaceWidth:
        typeof saved.workspaceWidth === "number"
          ? Math.max(280, Math.min(800, saved.workspaceWidth))
          : defaults.workspaceWidth,
      theme: ["system", "light", "dark"].includes(saved.theme)
        ? saved.theme
        : defaults.theme,
      restore:
        typeof saved.restore === "boolean" ? saved.restore : defaults.restore,
      sidebar:
        typeof saved.sidebar === "boolean" ? saved.sidebar : defaults.sidebar,
      workspace:
        typeof saved.workspace === "boolean"
          ? saved.workspace
          : !currentWindowShape().compact && defaults.workspace,
      todoExpandedBySession: saved.todoExpandedBySession && typeof saved.todoExpandedBySession === "object" && !Array.isArray(saved.todoExpandedBySession)
        ? Object.fromEntries(Object.entries(saved.todoExpandedBySession).filter((entry): entry is [string, boolean] => typeof entry[1] === "boolean"))
        : defaults.todoExpandedBySession,
      agentsBySession: saved.agentsBySession && typeof saved.agentsBySession === "object" && !Array.isArray(saved.agentsBySession)
        ? Object.fromEntries(Object.entries(saved.agentsBySession).filter((entry): entry is [string, string] => typeof entry[1] === "string"))
        : defaults.agentsBySession,
      runTimeoutMinutes: [0, 15, 30, 60, 120, 240].includes(saved.runTimeoutMinutes as number) ? saved.runTimeoutMinutes as number : defaults.runTimeoutMinutes,
      sidebarShow: showFilterByServer(saved.sidebarShow),
      homeShow: showFilterByServer(saved.homeShow),
      appTabs: uniqueTabs,
      activeTabId: typeof activeTabId === "string" ? activeTabId : "home",
      serverURL:
        typeof saved.serverURL === "string"
          ? saved.serverURL
          : defaults.serverURL,
      homeFilter: [
        "In progress",
        "Needs attention",
        "Completed",
        "Notifications",
      ].includes(saved.homeFilter)
        ? saved.homeFilter
        : defaults.homeFilter,
    };
    if (!value.restore) {
      return {
        ...defaults,
        theme: value.theme,
        serverURL: value.serverURL,
        restore: false,
      };
    }
    return {
      ...value,
      ...migrateLegacyShowFilters(value.sidebarShow, value.homeShow),
    };
  } catch {
    return defaults;
  }
}
export function savePreferences(value: Preferences) {
  try {
    localStorage.setItem("createcode.workspace", JSON.stringify(value));
  } catch {
    /* Private browser sessions may disable persistence. */
  }
}
export function selectTab(value: Preferences, tabId: string): Preferences {
  if (!value.appTabs.some((tab) => tab.id === tabId)) return value;
  return { ...value, activeTabId: tabId };
}
export function openProjectTab(value: Preferences, path: string): Preferences {
  if (!path) return value;
  const id = `project:${path}`;
  return {
    ...value,
    appTabs: value.appTabs.some((tab) => tab.id === id)
      ? value.appTabs
      : [...value.appTabs, { id, kind: "project", path }],
    activeTabId: id,
    workspaceProject: path,
  };
}
export function openSearchTab(value: Preferences, target?: SearchTarget): Preferences {
  return {
    ...value,
    appTabs: value.appTabs.some((tab) => tab.id === "search")
      ? value.appTabs.map((tab) => tab.id === "search" && tab.kind === "search" ? { ...tab, ...(target ? { target } : {}) } : tab)
      : [...value.appTabs, { id: "search", kind: "search", ...(target ? { target } : {}) }],
    activeTabId: "search",
  };
}
export function returnFromSearch(value: Preferences): Preferences {
  const search = value.appTabs.find((tab) => tab.kind === "search");
  const target = search?.kind === "search" ? search.target : undefined;
  const origin = target?.originTabId;
  return selectTab(value, origin && value.appTabs.some((tab) => tab.id === origin) ? origin : "home");
}
export function openNewSectionTab(value: Preferences, sectionId: string): Preferences {
  if (!sectionId) return value;
  const id = `new:${sectionId}`;
  return {
    ...value,
    appTabs: value.appTabs.some((tab) => tab.id === id)
      ? value.appTabs
      : [...value.appTabs, { id, kind: "new", sectionId }],
    activeTabId: id,
  };
}
export function convertNewSectionTab(value: Preferences, tabId: string, sessionId: string, cwd: string): Preferences {
  const index = value.appTabs.findIndex((tab) => tab.id === tabId && tab.kind === "new");
  if (index < 0 || !sessionId) return value;
  const wasActive = value.activeTabId === tabId;
  const existingIndex = value.appTabs.findIndex((tab) => tab.kind === "session" && tab.sessionId === sessionId);
  if (existingIndex >= 0) {
    const appTabs = value.appTabs.filter((tab) => tab.id !== tabId);
    return { ...value, appTabs, activeTabId: wasActive ? `session:${sessionId}` : value.activeTabId, workspaceProject: cwd || value.workspaceProject };
  }
  const appTabs = [...value.appTabs];
  appTabs[index] = { id: `session:${sessionId}`, kind: "session", sessionId, cwd };
  return { ...value, appTabs, activeTabId: wasActive ? `session:${sessionId}` : value.activeTabId, workspaceProject: cwd || value.workspaceProject };
}
export function reorderAppTab(value: Preferences, from: string, to: string): Preferences {
  if (from === to) return value;
  const source = value.appTabs.findIndex((tab) => tab.id === from);
  const target = value.appTabs.findIndex((tab) => tab.id === to);
  if (source < 0 || target < 0) return value;
  const appTabs = [...value.appTabs];
  const [tab] = appTabs.splice(source, 1);
  appTabs.splice(target, 0, tab);
  return { ...value, appTabs };
}
export function groupAppTab(value: Preferences, tabId: string, groupId: string): Preferences {
  if (!value.appTabs.some((tab) => tab.id === tabId)) return value;
  return {
    ...value,
    appTabs: value.appTabs.map((tab) => {
      if (tab.id !== tabId) return tab;
      const next = { ...tab } as AppTab & { groupId?: string };
      if (groupId) next.groupId = groupId;
      else delete next.groupId;
      return next;
    }),
  };
}
export function openSessionTab(value: Preferences, sessionId: string, cwd: string): Preferences {
  if (!sessionId) return value;
  const id = `session:${sessionId}`;
  return {
    ...value,
    appTabs: value.appTabs.some((tab) => tab.id === id)
      ? value.appTabs.map((tab) => tab.id === id && tab.kind === "session" ? { ...tab, cwd: cwd || tab.cwd } : tab)
      : [...value.appTabs, { id, kind: "session", sessionId, cwd }],
    activeTabId: id,
    workspaceProject: cwd || value.workspaceProject,
  };
}
export function closeAppTab(value: Preferences, tabId: string): Preferences {
  if (tabId === "home") return value;
  const index = value.appTabs.findIndex((tab) => tab.id === tabId);
  if (index < 0) return value;
  const appTabs = value.appTabs.filter((tab) => tab.id !== tabId);
  const activeTabId = value.activeTabId === tabId
    ? appTabs[Math.min(index, appTabs.length - 1)]?.id || "home"
    : value.activeTabId;
  return { ...value, appTabs, activeTabId };
}
export function connectPreferences(value: Preferences, serverURL: string): Preferences {
  const sameServer = value.serverURL.replace(/\/$/, "") === serverURL.replace(/\/$/, "");
  return sameServer
    ? { ...value, serverURL }
    : {
        ...value,
        serverURL,
        appTabs: [{ id: "home", kind: "home" }],
        activeTabId: "home",
        workspaceProject: "",
      };
}
export function displayDate(value: number) {
  return value
    ? new Date(value).toLocaleString(undefined, {
        month: "short",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
      })
    : "—";
}
