import { useCallback, useEffect, useState } from "react";
import type { KeyboardEvent } from "react";
import { Search } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { ConnectionsPanel } from "./ConnectionsPanel";
import { PluginsPanel } from "./PluginsPanel";
import type { HookRow, InstalledPlugin } from "./PluginsPanel";
import { SkillsPanel } from "./SkillsPanel";
import { errorText } from "./extensionsModel";
import type { MCPServer } from "./extensionsModel";

type HookEntry = { matcher: string; command: string; plugin: string };
type Hooks = { pre_tool: string[]; post_tool: string[]; pre_tool_hooks: HookEntry[]; post_tool_hooks: HookEntry[] };
type Tab = "connections" | "plugins" | "skills";
const TABS: Tab[] = ["connections", "plugins", "skills"];

export function Extensions() {
  const { t } = useI18n();
  const [tab, setTab] = useState<Tab>("connections");
  const [query, setQuery] = useState("");
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [plugins, setPlugins] = useState<InstalledPlugin[]>([]);
  const [hooks, setHooks] = useState<Hooks>();
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");
  const [canManage, setCanManage] = useState<boolean>();

  const reload = useCallback(async () => {
    try {
      const [mcp, list, hookList, settings] = await Promise.all([
        json<{ servers: Record<string, MCPServer>; warnings?: string[] }>("/mcp"),
        json<{ claude: InstalledPlugin[] }>("/plugins"),
        json<Hooks>("/hooks"),
        json<{ canEditUserConfig?: boolean }>("/settings"),
      ]);
      setServers(Object.values(mcp.servers || {}).sort((a, b) => a.name.localeCompare(b.name)));
      setWarnings(mcp.warnings || []);
      setPlugins([...(list.claude || [])].sort((a, b) => a.name.localeCompare(b.name) || a.dir.localeCompare(b.dir)));
      setHooks(hookList);
      setCanManage(settings.canEditUserConfig === true);
      setError("");
      setLoaded(true);
    } catch (reason) {
      setError(errorText(reason));
    }
  }, []);
  useEffect(() => { void reload(); }, [reload]);

  const labels: Record<Tab, string> = { connections: t("Connections (MCP)", "接続（MCP）"), plugins: t("Plugins", "プラグイン"), skills: t("Skills", "スキル") };
  const move = (event: KeyboardEvent<HTMLButtonElement>) => {
    const step = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    event.preventDefault();
    const next = TABS[(TABS.indexOf(tab) + step + TABS.length) % TABS.length];
    setTab(next);
    document.getElementById(`ext-tab-${next}`)?.focus();
  };
  const before = t("Before a tool", "ツールの前");
  const after = t("After a tool", "ツールの後");
  const hookRows: HookRow[] = hooks ? [
    ...hooks.pre_tool.map((command) => ({ when: before, from: "", command })),
    ...hooks.post_tool.map((command) => ({ when: after, from: "", command })),
    ...hooks.pre_tool_hooks.map((hook) => ({ when: before, from: hook.plugin, command: hook.command })),
    ...hooks.post_tool_hooks.map((hook) => ({ when: after, from: hook.plugin, command: hook.command })),
  ] : [];

  return <section className="extensions" aria-label={t("MCP and plugins", "MCPとプラグイン")}>
    <div className="ext-top">
      <div className="ext-tabs" role="tablist" aria-label={t("MCP and plugins", "MCPとプラグイン")}>
        {TABS.map((item) => <button key={item} id={`ext-tab-${item}`} type="button" role="tab" aria-selected={tab === item} aria-controls="ext-panel" tabIndex={tab === item ? 0 : -1} onClick={() => setTab(item)} onKeyDown={move}>{labels[item]}</button>)}
      </div>
      <label className="ext-search"><Search size={14} aria-hidden="true" />
        <input type="search" aria-label={t(`Search ${labels[tab]}`, `${labels[tab]}を検索`)} placeholder={t("Search", "検索")} value={query} maxLength={120} onChange={(event) => setQuery(event.target.value)} />
      </label>
    </div>
    {error && <div className="pv-actions" role="alert"><p className="pv-result">{t("Could not load this page.", "この画面を読み込めませんでした。")} {error}</p><button type="button" className="secondary" onClick={() => void reload()}>{t("Try again", "もう一度")}</button></div>}
    {canManage === false && <p className="pv-note" role="status">{t("Only an administrator of this server can make changes here.", "変更できるのは、このサーバーの管理者だけです。")}</p>}
    <div id="ext-panel" role="tabpanel" aria-labelledby={`ext-tab-${tab}`}>
      {!loaded ? !error && <p className="pv-note" role="status">{t("Loading…", "読み込み中…")}</p>
        : tab === "connections" ? <ConnectionsPanel servers={servers} warnings={warnings} query={query} canManage={canManage === true} reload={reload} />
        : tab === "plugins" ? <PluginsPanel plugins={plugins} hooks={hookRows} query={query} canManage={canManage === true} reload={reload} />
        : <SkillsPanel query={query} />}
    </div>
  </section>;
}
