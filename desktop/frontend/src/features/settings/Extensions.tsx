import { useI18n } from "../../i18n";
import { useCallback, useEffect, useState } from "react";
import { APIError, json } from "../../api";
import { MCPSignIn } from "./MCPSignIn";
import type { MCPAuth } from "./MCPSignIn";
import { MCPTrustConsentDialog } from "./MCPTrustConsentDialog";

type MCPServer = {
  name: string;
  source: string;
  transport: string;
  enabled: boolean;
  trusted: boolean;
  needsTrust: boolean;
  envKeys: string[];
  headerKeys: string[];
  native: boolean;
  digest?: string;
  command?: string;
  args?: string[];
  url?: string;
  auth?: MCPAuth;
};

type MCPServersResponse = { servers: Record<string, MCPServer>; warnings?: string[] };

type ClaudePlugin = {
  name: string;
  description: string;
  version: string;
  dir: string;
  trusted: boolean;
  /** Content digest the trust grant is bound to; empty when the plugin is disabled. */
  digest?: string;
  commands: number;
  skills: number;
  agents: number;
  warnings: string[];
  hasHooks: boolean;
  hasMCPServers: boolean;
};

type MarketplacePlugin = {
  id: string;
  name: string;
  version: string;
  description: string;
  installed: boolean;
  enabled: boolean;
  installedVersion?: string;
  updateAvailable: boolean;
};

type PluginsResponse = { items: unknown[]; claude: ClaudePlugin[] };

type HookEntry = { matcher: string; command: string; plugin: string };

type HooksResponse = {
  pre_tool: string[];
  post_tool: string[];
  pre_tool_hooks: HookEntry[];
  post_tool_hooks: HookEntry[];
  events: string[];
  warnings: string[];
};

type WebhookSettings = { configured: boolean; source: "environment" | "secret-store" | "none" };

type HookGroup = { plugin: string; matcher: string; commands: string[] };

function messageOf(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

function truncate(value: string, max = 80) {
  return value.length > max ? `${value.slice(0, max)}…` : value;
}

function groupHooks(entries: HookEntry[]): HookGroup[] {
  const groups = new Map<string, HookGroup>();
  for (const entry of entries) {
    const key = `${entry.plugin}\u0000${entry.matcher}`;
    const group = groups.get(key);
    if (group) group.commands.push(entry.command);
    else groups.set(key, { plugin: entry.plugin, matcher: entry.matcher, commands: [entry.command] });
  }
  return [...groups.values()];
}

function hasHookConfiguration(hooks: HooksResponse) {
  return hooks.pre_tool.length > 0 || hooks.post_tool.length > 0 || hooks.pre_tool_hooks.length > 0
    || hooks.post_tool_hooks.length > 0 || hooks.events.length > 0 || hooks.warnings.length > 0;
}

export function Extensions() {
  const { t, language } = useI18n();
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [serverWarnings, setServerWarnings] = useState<string[]>([]);
  const [plugins, setPlugins] = useState<ClaudePlugin[]>([]);
  const [marketplace, setMarketplace] = useState<MarketplacePlugin[]>([]);
  const [marketplaceConfigured, setMarketplaceConfigured] = useState<boolean | null>(null);
  const [marketplaceQuery, setMarketplaceQuery] = useState("");
  const [marketplaceLoading, setMarketplaceLoading] = useState(false);
  const [marketplaceBusy, setMarketplaceBusy] = useState("");
  const [marketplaceError, setMarketplaceError] = useState("");
  const [hooks, setHooks] = useState<HooksResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [canManage, setCanManage] = useState<boolean | null>(null);
  const [manageAccessError, setManageAccessError] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [consent, setConsent] = useState<MCPServer | null>(null);
  const [webhook, setWebhook] = useState<WebhookSettings | null>(null);
  const [webhookSecret, setWebhookSecret] = useState("");
  const [webhookBusy, setWebhookBusy] = useState(false);
  const [webhookError, setWebhookError] = useState("");
  const [webhookNotice, setWebhookNotice] = useState("");

  const reloadWebhook = useCallback(async () => {
    try {
      setWebhook(await json<WebhookSettings>("/notify/webhook"));
      setWebhookError("");
    } catch (reason) {
      setWebhookError(messageOf(reason));
    }
  }, []);

  const checkManageAccess = useCallback(async () => {
    setCanManage(null);
    setManageAccessError("");
    try {
      const settings = await json<{ canEditUserConfig?: boolean }>("/settings");
      setCanManage(settings.canEditUserConfig === true);
    } catch (reason) {
      setCanManage(false);
      setManageAccessError(messageOf(reason));
    }
  }, []);

  const reload = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      const [mcp, pluginList, hookConfig] = await Promise.all([
        json<MCPServersResponse>("/mcp"),
        json<PluginsResponse>("/plugins"),
        json<HooksResponse>("/hooks"),
      ]);
      setServers(Object.values(mcp.servers || {}).sort((a, b) => a.name.localeCompare(b.name)));
      setServerWarnings(mcp.warnings || []);
      setPlugins([...(pluginList.claude || [])].sort((a, b) => a.name.localeCompare(b.name) || a.dir.localeCompare(b.dir)));
      setHooks(hookConfig);
    } catch (reason) {
      setLoadError(messageOf(reason));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void reload(); }, [reload]);
  useEffect(() => { void reloadWebhook(); }, [reloadWebhook]);
  useEffect(() => { void checkManageAccess(); }, [checkManageAccess]);

  const searchMarketplace = useCallback(async (queryText: string) => {
    setMarketplaceLoading(true);
    setMarketplaceError("");
    try {
      const response = await json<{ items: MarketplacePlugin[]; catalogConfigured: boolean }>(`/plugins/marketplace?q=${encodeURIComponent(queryText.trim())}`);
      setMarketplace(response.items || []);
      setMarketplaceConfigured(response.catalogConfigured);
      return response.items || [];
    } catch (reason) {
      setMarketplaceError(messageOf(reason));
      setMarketplaceConfigured(null);
      return null;
    } finally {
      setMarketplaceLoading(false);
    }
  }, []);

  useEffect(() => { void searchMarketplace(""); }, [searchMarketplace]);

  async function saveWebhook() {
    if (webhookBusy || canManage !== true || !webhookSecret.trim()) return;
    setWebhookBusy(true);
    setWebhookError("");
    setWebhookNotice("");
    try {
      const saved = await json<WebhookSettings>("/notify/webhook", "PUT", { webhookSecret });
      setWebhook(saved);
      setWebhookSecret("");
      setWebhookNotice(t("Webhook saved to the current user's protected secret store.", "Webhookを現在のユーザーの保護されたシークレットストアに保存しました。"));
    } catch (reason) {
      setWebhookError(messageOf(reason));
    } finally {
      setWebhookBusy(false);
    }
  }

  async function clearWebhook() {
    if (webhookBusy || canManage !== true) return;
    setWebhookBusy(true);
    setWebhookError("");
    setWebhookNotice("");
    try {
      const next = await json<WebhookSettings>("/notify/webhook", "DELETE");
      setWebhook(next);
      setWebhookSecret("");
      setWebhookNotice(next.configured
        ? t("The saved webhook was removed. An environment setting is still active.", "保存したWebhookを削除しました。環境変数の設定は引き続き有効です。")
        : t("The saved webhook was removed.", "保存したWebhookを削除しました。"));
    } catch (reason) {
      setWebhookError(messageOf(reason));
    } finally {
      setWebhookBusy(false);
    }
  }

  async function updateServer(server: MCPServer, change: { trusted: boolean } | { enabled: boolean }) {
    if (busy || canManage !== true) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const body: Record<string, unknown> = { name: server.name, source: server.source, ...change };
      if ("trusted" in change && change.trusted && server.digest) body.digest = server.digest;
      const updated = await json<MCPServer>("/mcp", "PUT", body);
      setServers((current) => current.map((item) => item.name === server.name ? { ...item, ...updated } : item));
      setNotice(`${server.name} ${"trusted" in change ? "trust updated" : "enabled state updated"}.`);
    } catch (reason) {
      if (reason instanceof APIError && reason.status === 409) {
        setError(t("MCP server definitions changed on the server. The list was reloaded; review it before retrying.", "サーバー上のMCP定義が変更されたため、一覧を再読み込みしました。内容を確認してください。"));
        await reload();
      } else {
        setError(`Could not update ${server.name}. ${messageOf(reason)}`);
      }
    } finally {
      setBusy(false);
    }
  }

  async function updatePlugin(plugin: ClaudePlugin, trusted: boolean) {
    if (busy || canManage !== true) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const body: Record<string, unknown> = { name: plugin.name, trusted };
      // Bind the grant to the content listed here, so a plugin edited after the
      // list loaded is rejected (409) instead of being trusted blind.
      if (trusted && plugin.digest) body.digest = plugin.digest;
      await json<{ name: string; trusted: boolean }>("/plugins", "PUT", body);
      setNotice(t(`${plugin.name} ${trusted ? "trusted" : "untrusted"}.`, `${plugin.name}の信頼設定を${trusted ? "有効" : "解除"}しました。`));
      await reload();
    } catch (reason) {
      if (reason instanceof APIError && reason.status === 409) {
        setError(t(`${plugin.name} changed after the list loaded. The list was reloaded; review it before trusting it.`, `一覧の読み込み後に${plugin.name}が変更されたため、一覧を再読み込みしました。内容を確認してから信頼してください。`));
        await reload();
        return;
      }
      setError(`Could not update ${plugin.name}. ${messageOf(reason)}`);
    } finally {
      setBusy(false);
    }
  }

  async function installMarketplacePlugin(item: MarketplacePlugin, update: boolean) {
    if (marketplaceBusy || canManage !== true) return;
    setMarketplaceBusy(item.id);
    setMarketplaceError("");
    setNotice("");
    try {
      await json(`/plugins/marketplace/${encodeURIComponent(item.id)}/${update ? "update" : "install"}`, "POST", undefined, { "Idempotency-Key": crypto.randomUUID() });
      setNotice(update
        ? t(`${item.name} was updated.`, `${item.name}を更新しました。`)
        : t(`${item.name} was installed and remains disabled until you enable it.`, `${item.name}をインストールしました。有効化するまで無効のままです。`));
      await searchMarketplace(marketplaceQuery);
    } catch (reason) {
      const refreshed = await searchMarketplace(marketplaceQuery);
      const current = refreshed?.find((candidate) => candidate.id === item.id);
      if (current?.installed && (!update || !current.updateAvailable)) {
        setNotice(update
          ? t(`${item.name} is up to date. The server now reports the current version as installed.`, `${item.name}は最新です。サーバー上では最新バージョンが導入済みです。`)
          : t(`${item.name} is installed and remains disabled. The server reports it as installed.`, `${item.name}はインストール済みで無効です。サーバー上では導入済みです。`));
        setMarketplaceError("");
      } else if (refreshed === null) {
        setMarketplaceError(t(`${item.name}: the result could not be confirmed. Search the catalog again before retrying.`, `${item.name}：結果を確認できませんでした。再試行する前にカタログを再検索してください。`));
      } else {
        setMarketplaceError(`${item.name}: ${messageOf(reason)} ${update ? t("The server still reports an update available.", "サーバー上では更新がまだ必要と表示されています。") : t("The server does not report this plugin as installed.", "サーバー上では未インストールと表示されています。")}`);
      }
    } finally {
      setMarketplaceBusy("");
    }
  }

  async function setMarketplacePluginEnabled(item: MarketplacePlugin, enabled: boolean) {
    if (marketplaceBusy || canManage !== true) return;
    setMarketplaceBusy(item.id);
    setMarketplaceError("");
    try {
      await json(`/plugins/marketplace/${encodeURIComponent(item.id)}/${enabled ? "enable" : "disable"}`, "POST", undefined, { "Idempotency-Key": crypto.randomUUID() });
      setMarketplace((items) => items.map((candidate) => candidate.id === item.id ? { ...candidate, enabled } : candidate));
      setNotice(enabled
        ? t(`${item.name} was enabled. The catalog does not declare its permissions; use it only after reviewing it through a trusted source.`, `${item.name}を有効化しました。このカタログは権限を宣言していません。信頼できる情報源で内容を確認してから使用してください。`)
        : t(`${item.name} was disabled.`, `${item.name}を無効化しました。`));
    } catch (reason) {
      const refreshed = await searchMarketplace(marketplaceQuery);
      const current = refreshed?.find((candidate) => candidate.id === item.id);
      if (current?.enabled === enabled) {
        setNotice(t(`${item.name} is ${enabled ? "enabled" : "disabled"}. The server reports this state.`, `${item.name}は${enabled ? "有効" : "無効"}です。サーバー上ではこの状態です。`));
        setMarketplaceError("");
      } else if (refreshed === null || !current) {
        setMarketplaceError(t(`${item.name}: the result could not be confirmed. Search the catalog again before retrying.`, `${item.name}：結果を確認できませんでした。再試行する前にカタログを再検索してください。`));
      } else {
        setMarketplaceError(`${item.name}: ${messageOf(reason)} ${t("The server still reports the previous state.", "サーバー上では変更前の状態が表示されています。")}`);
      }
    } finally {
      setMarketplaceBusy("");
    }
  }

  return (
    <section className="extensions" aria-label={t("Extensions", "拡張機能")}>
      {loading && <p role="status">{t('Loading extensions…', '拡張機能を読み込み中…')}</p>}
      {loadError && (
        <div role="alert" className="session-management-load-error">
          <p>{t("Could not load MCP servers, plugins, and hooks.", "MCPサーバー、プラグイン、フックを読み込めませんでした。")} {loadError}</p>
          <button type="button" disabled={loading} onClick={() => void reload()}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}
      {error && <p role="alert" aria-live="assertive" className="field-error">{error}</p>}
      {notice && <p role="status" aria-live="polite" className="session-management-notice">{notice}</p>}
      {canManage === null ? (
        <p role="status">{t("Checking extension management access…", "拡張機能の管理権限を確認中…")}</p>
      ) : !canManage ? (
        <div role={manageAccessError ? "alert" : "status"} className="extensions-warnings">
          <p>{manageAccessError
            ? t("Could not confirm management access. Changes are disabled until access can be checked again.", "管理権限を確認できません。再確認できるまで変更操作を無効にしています。")
            : t("This server requires admin access to install, update, enable, or trust extensions and MCP servers. Ask the server administrator.", "このサーバーで拡張機能やMCPサーバーを導入・更新・有効化・信頼するには管理者権限が必要です。サーバー管理者に依頼してください。")}
            {manageAccessError && <> {manageAccessError} <button type="button" onClick={() => void checkManageAccess()}>{t("Retry", "再試行")}</button></>}
          </p>
        </div>
      ) : null}

      <section aria-labelledby="mcp-servers-title">
        <h3 id="mcp-servers-title">{t("MCP servers", "MCPサーバー")}</h3>
        {consent && <MCPTrustConsentDialog
          server={consent}
          busy={busy}
          onCancel={() => setConsent(null)}
          onConfirm={() => { const target = consent; void updateServer(target, { trusted: true }).finally(() => setConsent(null)); }}
        />}
        {serverWarnings.length > 0 && (
          <ul className="extensions-warnings" aria-label={t("MCP warnings", "MCPの警告")}>
            {serverWarnings.map((warning, index) => <li key={`${warning}-${index}`}>{warning}</li>)}
          </ul>
        )}
        {!loading && !loadError && (servers.length ? (
          <div>
            {servers.map((server) => (
              <article className="session-management-row" key={server.name}>
                <div className="session-management-copy">
                  <strong>{server.name}</strong>
                  <small>
                    {server.source} · {server.transport || "unknown"}
                    {server.command ? ` · ${server.command}` : ""}
                    {server.url ? ` · ${server.url}` : ""}
                  </small>
                  <small>
                    {server.envKeys.length} {t("env keys", "環境変数キー")} · {server.headerKeys.length} {t("header keys", "ヘッダーキー")} ·{" "}
                    {server.trusted ? t("Trusted", "信頼済み") : t("Untrusted", "未信頼")} · {server.enabled ? t("Enabled", "有効") : t("Disabled", "無効")}
                  </small>
                  <MCPSignIn server={server} canManage={canManage === true} onChanged={() => void reload()} />
                </div>
                <div className="session-management-actions">
                  <label className="extensions-toggle">
                    <input
                      type="checkbox"
                      aria-label={t(`Trusted ${server.name}`, `${server.name}を信頼`)}
                      checked={server.trusted}
                      disabled={busy || canManage !== true}
                      // Granting trust always goes through the consent dialog, which shows the full command.
                      onChange={(event) => event.target.checked ? setConsent(server) : void updateServer(server, { trusted: false })}
                    />
                    {t("Trusted", "信頼済み")}
                  </label>
                  <label className="extensions-toggle">
                    <input
                      type="checkbox"
                      aria-label={t(`Enabled ${server.name}`, `${server.name}を有効化`)}
                      checked={server.enabled}
                      disabled={busy || canManage !== true}
                      onChange={(event) => void updateServer(server, { enabled: event.target.checked })}
                    />
                    {t("Enabled", "有効")}
                  </label>
                  {!server.native && <small className="extensions-toggle-note">{t("Saved in your settings; the source file is not changed.", "設定に保存され、定義元のファイルは変更しません。")}</small>}
                </div>
              </article>
            ))}
          </div>
        ) : <p className="session-management-empty">{t("No MCP servers configured.", "MCPサーバーは設定されていません。")}</p>)}
      </section>

      <section aria-labelledby="marketplace-title">
        <h3 id="marketplace-title">{t("Extension marketplace", "拡張機能マーケット")}</h3>
        <p className="extensions-note">{t("Search the configured catalog. New installations stay disabled; review and enable them separately.", "設定済みカタログを検索します。新規インストールは無効のままなので、内容を確認して別途有効化してください。")}</p>
        <p className="extensions-warnings" role="note">{t("Catalog entries do not declare plugin permissions or capabilities. Review a plugin through a trusted source before enabling it.", "カタログ項目にはプラグインの権限や機能の宣言がありません。有効化する前に信頼できる情報源で内容を確認してください。")}</p>
        <form className="extensions-marketplace-search" onSubmit={(event) => { event.preventDefault(); void searchMarketplace(marketplaceQuery); }}>
          <input aria-label={t("Search extensions", "拡張機能を検索")} value={marketplaceQuery} maxLength={120} onChange={(event) => setMarketplaceQuery(event.target.value)} placeholder={t("Search by name or description", "名前や説明で検索")} />
          <button type="submit" disabled={marketplaceLoading}>{marketplaceLoading ? t("Searching…", "検索中…") : t("Search", "検索")}</button>
        </form>
        {marketplaceError && <p className="field-error" role="alert">{marketplaceError}</p>}
        {marketplaceLoading ? <p role="status">{t("Loading catalog…", "カタログを読み込み中…")}</p> : marketplace.length ? (
          <div className="extensions-marketplace-list">
            {marketplace.map((item) => <article className="session-management-row" key={item.id}>
              <div className="session-management-copy">
                <strong>{item.name} <small>{item.version}</small></strong>
                <small>{item.description || item.id}</small>
                {item.installed && <small>{t("Installed", "インストール済み")}: {item.installedVersion || t("unknown version", "バージョン不明")}</small>}
              </div>
              <div className="session-management-actions">
                {item.installed && <label className="extensions-toggle"><input type="checkbox" checked={item.enabled} disabled={!!marketplaceBusy || canManage !== true} onChange={(event) => void setMarketplacePluginEnabled(item, event.target.checked)} aria-label={t(`${item.enabled ? "Disable" : "Enable"} ${item.name}`, `${item.name}を${item.enabled ? "無効化" : "有効化"}`)} />{item.enabled ? t("Enabled", "有効") : t("Disabled", "無効")}</label>}
                {!item.installed ? <button type="button" disabled={!!marketplaceBusy || canManage !== true} onClick={() => void installMarketplacePlugin(item, false)}>{marketplaceBusy === item.id ? t("Installing…", "インストール中…") : t("Install", "インストール")}</button>
                  : item.updateAvailable ? <button type="button" disabled={!!marketplaceBusy || canManage !== true} onClick={() => void installMarketplacePlugin(item, true)}>{marketplaceBusy === item.id ? t("Updating…", "更新中…") : t("Update", "更新")}</button>
                    : <span className="extensions-marketplace-current">{t("Up to date", "最新")}</span>}
              </div>
            </article>)}
          </div>
        ) : !marketplaceError && marketplaceConfigured === false ? (
          <div className="extensions-catalog-empty" role="status">
            <strong>{t("No catalog configured", "カタログが未設定です")}</strong>
            <p>{t(
              "A server admin must add a trusted catalog. For a server you manage, set CREATECODE_PLUGIN_CATALOG or add valid entries under the server user's ~/.createcode/plugins/catalog.",
              "サーバー管理者が信頼できるカタログを設定する必要があります。自分で管理するサーバーでは、CREATECODE_PLUGIN_CATALOGを設定するか、サーバー実行ユーザーの~/.createcode/plugins/catalogに有効な項目を追加してください。",
            )}</p>
            <p>{t("If you don't manage this server, ask its admin.", "このサーバーを管理していない場合は、管理者に依頼してください。")}</p>
          </div>
        ) : !marketplaceError ? <p className="session-management-empty">{t("No matching catalog extensions.", "検索に一致するカタログ拡張機能はありません。")}</p> : null}
      </section>

      <section aria-labelledby="claude-plugins-title">
        <h3 id="claude-plugins-title">{t("Claude plugins", "Claudeプラグイン")}</h3>
        <p className="extensions-note">{t("Hooks and MCP servers only run for trusted plugins. Each MCP server still needs its own trust.", "フックとMCPサーバーは信頼済みプラグインでのみ動作します。各サーバーにも信頼設定が必要です。")}</p>
        {!loading && !loadError && (plugins.length ? (
          <div>
            {plugins.map((plugin) => (
              <article className="session-management-row" key={`${plugin.name}-${plugin.dir}`}>
                <div className="session-management-copy">
                  <strong>{plugin.name}{plugin.version ? ` ${plugin.version}` : ""}</strong>
                  {plugin.description && <small>{plugin.description}</small>}
                  <small>{plugin.dir}</small>
                  <small>{plugin.commands} {t("commands", "コマンド")} · {plugin.skills} {t("skills", "スキル")} · {plugin.agents} {t("agents", "エージェント")}</small>
                  {(plugin.hasHooks || plugin.hasMCPServers) && (
                    <div className="extensions-badges">
                      {plugin.hasHooks && <span>{t("Hooks", "フック")}</span>}
                      {plugin.hasMCPServers && <span>{t("MCP servers", "MCPサーバー")}</span>}
                    </div>
                  )}
                  {plugin.warnings.length > 0 && (
                    <ul className="extensions-warnings" aria-label={t(`Warnings for ${plugin.name}`, `${plugin.name}の警告`)}>
                      {plugin.warnings.map((warning, index) => <li key={`${warning}-${index}`}>{warning}</li>)}
                    </ul>
                  )}
                </div>
                <div className="session-management-actions">
                  <label className="extensions-toggle">
                    <input
                      type="checkbox"
                      aria-label={t(`Trusted plugin ${plugin.name}`, `プラグイン ${plugin.name}を信頼`)}
                      checked={plugin.trusted}
                      disabled={busy || canManage !== true}
                      onChange={(event) => void updatePlugin(plugin, event.target.checked)}
                    />
                    {t("Trusted", "信頼済み")}
                  </label>
                </div>
              </article>
            ))}
          </div>
        ) : <p className="session-management-empty">{t("No Claude plugins configured.", "Claudeプラグインは設定されていません。")}</p>)}
      </section>

      <section aria-labelledby="hooks-title">
        <h3 id="hooks-title">{t("Hooks", "フック")}</h3>
        {!loading && !loadError && hooks && (hasHookConfiguration(hooks) ? (
          <div>
            {(hooks.pre_tool.length > 0 || hooks.post_tool.length > 0) && (
              <div>
                <h4>{t("Legacy commands", "従来のコマンド")}</h4>
                <ul className="extensions-hook-list">
                  {hooks.pre_tool.map((command, index) => <li key={`pre-${index}`}>{t("Pre-tool:", "ツール実行前:")} <span>{truncate(command)}</span></li>)}
                  {hooks.post_tool.map((command, index) => <li key={`post-${index}`}>{t("Post-tool:", "ツール実行後:")} <span>{truncate(command)}</span></li>)}
                </ul>
              </div>
            )}
            {(["pre_tool_hooks", "post_tool_hooks"] as const).map((phase) => {
              const groups = groupHooks(hooks[phase]);
              if (!groups.length) return null;
              return (
                <div key={phase}>
                  <h4>{phase === "pre_tool_hooks" ? t("Plugin pre-tool hooks", "プラグインのツール実行前フック") : t("Plugin post-tool hooks", "プラグインのツール実行後フック")}</h4>
                  <ul className="extensions-hook-list">
                    {groups.map((group) => (
                      <li key={`${group.plugin}-${group.matcher}`}>
                        {group.plugin || "Local"} · {group.matcher || "all tools"} · {group.commands.length} hook{group.commands.length === 1 ? "" : "s"}
                        <small>{group.commands.map((command) => truncate(command)).join(" | ")}</small>
                      </li>
                    ))}
                  </ul>
                </div>
              );
            })}
            {hooks.events.length > 0 && (
              <div>
                <h4>{t("Unsupported events", "未対応のイベント")}</h4>
                <ul className="extensions-hook-list" aria-label={t("Unsupported hook events", "未対応のフックイベント")}>
                  {hooks.events.map((event, index) => <li key={`${event}-${index}`}>{event}</li>)}
                </ul>
              </div>
            )}
            {hooks.warnings.length > 0 && (
              <div>
                <h4>{t("Warnings", "警告")}</h4>
                <ul className="extensions-warnings" aria-label={t("Hook warnings", "フックの警告")}>
                  {hooks.warnings.map((warning, index) => <li key={`${warning}-${index}`}>{warning}</li>)}
                </ul>
              </div>
            )}
          </div>
        ) : <p className="session-management-empty">{t("No hooks configured.", "フックは設定されていません。")}</p>)}
      </section>

      <section aria-labelledby="slack-webhook-title">
        <h3 id="slack-webhook-title">{t("Slack-compatible notifications", "Slack互換通知")}</h3>
        <p className="extensions-note">
          {t("Save an HTTPS incoming webhook for approved notify tool calls. Saving this setting does not send a message. A project's .createcode/notify.json can override this default.", "承認されたnotifyツール実行で使うHTTPS incoming webhookを保存します。設定の保存だけではメッセージを送信しません。プロジェクトの.createcode/notify.jsonでこの既定値を上書きできます。")}
        </p>
        {webhookError && <p role="alert" className="field-error">{webhookError}</p>}
        {webhookNotice && <p role="status" className="session-management-notice">{webhookNotice}</p>}
        <p role="status">
          {webhook?.source === "environment"
            ? t("A webhook is managed by CREATECODE_NOTIFY_WEBHOOK.", "WebhookはCREATECODE_NOTIFY_WEBHOOKで管理されています。")
            : webhook?.source === "secret-store"
              ? t("A webhook is saved in the current user's secret store. Its URL is never returned to the UI.", "Webhookは現在のユーザーのシークレットストアに保存済みです。URLは画面へ返しません。")
              : t("No default webhook is saved.", "既定Webhookは保存されていません。")}
        </p>
        <label>
          {t("HTTPS incoming webhook URL", "HTTPS incoming webhook URL")}
          <input
            type="password"
            autoComplete="new-password"
            spellCheck={false}
            value={webhookSecret}
            disabled={webhookBusy || canManage !== true || webhook?.source === "environment"}
            onChange={(event) => setWebhookSecret(event.target.value)}
            placeholder="https://hooks.slack.com/services/..."
          />
        </label>
        <div className="session-management-actions">
          <button type="button" className="primary" disabled={webhookBusy || canManage !== true || !webhookSecret.trim() || webhook?.source === "environment"} onClick={() => void saveWebhook()}>
            {webhookBusy ? t("Saving…", "保存中…") : t("Save webhook", "Webhookを保存")}
          </button>
          {webhook?.source === "secret-store" && <button type="button" className="secondary" disabled={webhookBusy || canManage !== true} onClick={() => void clearWebhook()}>{t("Remove saved webhook", "保存したWebhookを削除")}</button>}
        </div>
      </section>
    </section>
  );
}
