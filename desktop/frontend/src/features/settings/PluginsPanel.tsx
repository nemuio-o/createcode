import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronRight, RefreshCw } from "lucide-react";
import { APIError, json } from "../../api";
import { useI18n } from "../../i18n";
import { ExtensionRow, Initial, Switch, Warnings } from "./ExtensionParts";
import { errorText, matches } from "./extensionsModel";

export type InstalledPlugin = {
  name: string;
  description: string;
  version: string;
  dir: string;
  trusted: boolean;
  digest?: string;
  commands: number;
  skills: number;
  agents: number;
  warnings: string[];
  hasHooks: boolean;
  hasMCPServers: boolean;
  /** The marketplace it came from; empty for one found in a folder. */
  source?: string;
  commandNames?: string[];
  skillNames?: string[];
  agentNames?: string[];
  hookCommands?: string[];
  mcpServers?: string[];
};
type SourcePlugin = { name: string; description: string; category: string; author: string; version: string; homepage: string; installable: boolean; reason: string; installed: boolean };
type PluginSource = { id: string; repo: string; name: string; owner: string; updatedAt: string; plugins: SourcePlugin[] };
type CatalogPlugin = { id: string; name: string; version: string; description: string; installed: boolean; enabled: boolean; installedVersion?: string; updateAvailable: boolean };
export type HookRow = { when: string; from: string; command: string };

/** Offered, never fetched before it is chosen. */
const OFFICIAL = { repo: "anthropics/claude-plugins-official", name: "Anthropic" };
const PAGE = 24;

/** Plugins: what is installed, with its contents to review, and marketplaces to install from. */
export function PluginsPanel({ plugins, hooks, query, canManage, reload }: {
  plugins: InstalledPlugin[];
  /** Commands that already run around tools, from folders and plugins in use. */
  hooks: HookRow[];
  query: string;
  canManage: boolean;
  reload: () => Promise<void>;
}) {
  const { t } = useI18n();
  const [sources, setSources] = useState<PluginSource[]>([]);
  const [catalog, setCatalog] = useState<CatalogPlugin[]>([]);
  const [open, setOpen] = useState("");
  const [working, setWorking] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [adding, setAdding] = useState(false);
  const [repo, setRepo] = useState("");
  const [removing, setRemoving] = useState("");
  const [limit, setLimit] = useState(PAGE);
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);

  const loadSources = useCallback(async () => {
    try {
      const [list, own] = await Promise.all([
        json<{ sources: PluginSource[] }>("/plugins/sources"),
        json<{ items: CatalogPlugin[] }>("/plugins/marketplace?q="),
      ]);
      if (alive.current) {
        setSources(list.sources ?? []);
        setCatalog(own.items ?? []);
      }
      return { sources: list.sources ?? [], catalog: own.items ?? [] };
    } catch (reason) {
      if (alive.current) setError(errorText(reason));
      return undefined;
    }
  }, []);
  useEffect(() => { void loadSources(); }, [loadSources]);

  type Lists = { sources: PluginSource[]; catalog: CatalogPlugin[] };
  /** `happened` looks at the fresh lists: when an answer was lost but the change is there, it is not an error. */
  const run = async (id: string, work: () => Promise<string | void>, happened?: (lists: Lists) => boolean) => {
    if (working) return;
    setWorking(id);
    setError("");
    setNotice("");
    try {
      const done = await work();
      if (alive.current && done) setNotice(done);
    } catch (reason) {
      const lists = await loadSources();
      if (alive.current && !(lists && happened?.(lists))) setError(errorText(reason));
    } finally {
      await Promise.all([reload(), loadSources()]);
      if (alive.current) setWorking("");
    }
  };

  const setUsed = (plugin: InstalledPlugin, on: boolean) => run(plugin.name, async () => {
    try {
      await json("/plugins", "PUT", { name: plugin.name, trusted: on, ...(on && plugin.digest ? { digest: plugin.digest } : {}) });
    } catch (reason) {
      if (reason instanceof APIError && reason.status === 409) throw new Error(t(`${plugin.name} changed since this list was loaded. Look at it again before turning it on.`, `${plugin.name} の中身が変わりました。もう一度確認してからオンにしてください。`));
      throw reason;
    }
  });
  const addSource = (value: string) => run("source", async () => {
    await json("/plugins/sources", "POST", { repo: value.trim() });
    setAdding(false);
    setRepo("");
  });
  const install = (source: PluginSource, item: SourcePlugin) => run(`${source.id}/${item.name}`, async () => {
    await json(`/plugins/sources/${encodeURIComponent(source.id)}/plugins/${encodeURIComponent(item.name)}/install`, "POST");
    setOpen(item.name);
    return t(`${item.name} was added. It is off: look at what is inside, then turn it on.`, `${item.name} を追加しました。まだオフです。中身を見てからオンにしてください。`);
  }, (lists) => lists.sources.some((entry) => entry.id === source.id && entry.plugins.some((plugin) => plugin.name === item.name && plugin.installed)));
  /** Reads the list again, then replaces the files. Changed files end the approval, so it has to be turned on again. */
  const updatePlugin = (plugin: InstalledPlugin) => run(plugin.name, async () => {
    const source = encodeURIComponent(plugin.source ?? "");
    await json(`/plugins/sources/${source}/refresh`, "POST");
    const now = await json<InstalledPlugin>(`/plugins/sources/${source}/plugins/${encodeURIComponent(plugin.name)}/install`, "POST");
    if (now.digest === plugin.digest) return t(`${plugin.name} is up to date.`, `${plugin.name} は最新です。`);
    return plugin.trusted
      ? t(`${plugin.name} was updated and is off. Look at what changed, then turn it on.`, `${plugin.name} を更新し、オフにしました。中身を見てからオンにしてください。`)
      : t(`${plugin.name} was updated.`, `${plugin.name} を更新しました。`);
  });
  const uninstall = (plugin: InstalledPlugin) => run(plugin.name, async () => {
    await json(`/plugins/sources/${encodeURIComponent(plugin.source ?? "")}/plugins/${encodeURIComponent(plugin.name)}/install`, "DELETE");
    setRemoving("");
    setOpen("");
  });
  const changeCatalog = (item: CatalogPlugin, action: "install" | "update" | "enable" | "disable") => run(item.id, async () => {
    await json(`/plugins/marketplace/${encodeURIComponent(item.id)}/${action}`, "POST", undefined, { "Idempotency-Key": crypto.randomUUID() });
  }, (lists) => {
    const now = lists.catalog.find((entry) => entry.id === item.id);
    return !!now && (action === "install" ? now.installed : action === "update" ? !now.updateAvailable : now.enabled === (action === "enable"));
  });
  const toggle = (plugin: InstalledPlugin, on: boolean) => {
    // Turning it on lets its code run, so what it runs is shown first.
    if (on && open !== plugin.name && (plugin.hasHooks || plugin.hasMCPServers)) {
      setOpen(plugin.name);
      setNotice(t(`${plugin.name} can run commands. Look at them, then turn it on.`, `${plugin.name} はコマンドを実行できます。内容を見てからオンにしてください。`));
      return;
    }
    return setUsed(plugin, on);
  };

  const shown = plugins.filter((plugin) => matches(query, plugin.name, plugin.description));
  const items = sources.flatMap((source) => source.plugins.filter((item) => !item.installed && matches(query, item.name, item.description, item.category)).map((item) => ({ source, item })));
  const ownItems = catalog.filter((item) => matches(query, item.name, item.description));
  const contents = (plugin: InstalledPlugin) => [
    plugin.skills && t(`${plugin.skills} skills`, `スキル${plugin.skills}`),
    plugin.commands && t(`${plugin.commands} commands`, `コマンド${plugin.commands}`),
    plugin.agents && t(`${plugin.agents} agents`, `エージェント${plugin.agents}`),
    plugin.hasHooks && t("hooks", "フック"),
    plugin.hasMCPServers && "MCP",
  ].filter(Boolean).join(t(", ", "、"));
  const inside = (plugin: InstalledPlugin) => ([
    [t("Skills", "スキル"), plugin.skillNames],
    [t("Commands", "コマンド"), plugin.commandNames],
    [t("Agents", "エージェント"), plugin.agentNames],
    [t("MCP servers", "MCPサーバー"), plugin.mcpServers],
  ] as const).filter(([, names]) => !!names?.length);

  return <div className="ext-panel">
    {error && <p className="pv-result" role="alert">{error}</p>}
    {notice && <p className="pv-result" role="status">{notice}</p>}
    {(shown.length > 0 || !query) && <section aria-labelledby="ext-plugins">
      <h4 id="ext-plugins">{t("Installed", "追加済み")}</h4>
      {shown.length ? <ul className="pv-list">
        {shown.map((plugin, index) => <ExtensionRow key={`${plugin.name}-${plugin.dir}`} id={`ext-plugin-${index}`} name={plugin.name}
          detail={contents(plugin) || t("Nothing CreateCode can use", "CreateCode で使えるものはありません")}
          open={open === plugin.name} onOpen={() => { setRemoving(""); setOpen(open === plugin.name ? "" : plugin.name); }}
          action={<Switch label={t(`Use ${plugin.name}`, `${plugin.name} を使う`)} checked={plugin.trusted} disabled={!!working || !canManage} onChange={(on) => toggle(plugin, on)} />}>
          {plugin.description && <p className="pv-note">{plugin.description}</p>}
          <dl className="ext-facts">
            {inside(plugin).map(([label, names]) => <div key={label}><dt>{label}</dt><dd>{names!.join(", ")}</dd></div>)}
            {!!plugin.hookCommands?.length && <div><dt>{t("Commands it runs", "実行するコマンド")}</dt><dd>{plugin.hookCommands.map((command, at) => <code key={at}>{command}</code>)}</dd></div>}
            <div><dt>{t("Folder", "フォルダ")}</dt><dd>{plugin.dir}</dd></div>
            {plugin.version && <div><dt>{t("Version", "バージョン")}</dt><dd>{plugin.version}</dd></div>}
          </dl>
          <Warnings items={plugin.warnings} label={t("Notices", "注意")} />
          {canManage && plugin.source && (removing === plugin.name
            ? <div className="pv-confirm" role="group" aria-label={t(`Remove ${plugin.name}`, `${plugin.name} を削除`)}>
              <p>{t("Its files are deleted from this server.", "ファイルをこのサーバーから削除します。")}</p>
              <div className="pv-actions">
                <button type="button" className="danger" disabled={!!working} onClick={() => void uninstall(plugin)}>{t("Remove", "削除する")}</button>
                <button ref={(node) => node?.focus()} type="button" className="secondary" disabled={!!working} onClick={() => setRemoving("")}>{t("Cancel", "キャンセル")}</button>
              </div>
            </div>
            : <div className="pv-actions">
              {sources.some((source) => source.id === plugin.source) && <button type="button" className="secondary" disabled={!!working} onClick={() => void updatePlugin(plugin)}>{working === plugin.name ? t("Updating…", "更新中…") : t("Check for an update", "更新を確認")}</button>}
              <button type="button" className="text-button pv-remove" disabled={!!working} onClick={() => setRemoving(plugin.name)}>{t("Remove…", "削除…")}</button>
            </div>)}
        </ExtensionRow>)}
      </ul> : <p className="ext-empty">{t("No plugins yet. A plugin adds skills, commands, and services together.", "プラグインはまだありません。スキル、コマンド、サービスをまとめて追加できます。")}</p>}
    </section>}

    <section aria-labelledby="ext-market">
      <div className="pv-section-head">
        <h4 id="ext-market">{t("Find plugins", "プラグインを探す")}</h4>
        {canManage && !adding && <button type="button" className="secondary" onClick={() => setAdding(true)}>{t("Add a marketplace", "入手先を追加")}</button>}
      </div>
      {adding && <form className="pv-form ext-form" aria-label={t("Add a marketplace", "入手先を追加")} onSubmit={(event) => { event.preventDefault(); if (repo.trim()) void addSource(repo); }}>
        <label className="pv-field">{t("GitHub repository", "GitHub リポジトリ")}
          <input ref={(node) => { if (node && !node.dataset.seen) { node.dataset.seen = "true"; node.focus(); } }} autoComplete="off" spellCheck={false} placeholder="owner/repository" value={repo} disabled={!!working} onChange={(event) => setRepo(event.target.value)} />
        </label>
        <p className="pv-note">{t("A public repository with a Claude Code plugin marketplace. Add only ones you trust.", "Claude Code のプラグイン一覧がある公開リポジトリです。信頼できるものだけを追加してください。")}</p>
        <div className="pv-actions">
          <button type="submit" className="primary" disabled={!!working || !repo.trim()}>{working === "source" ? t("Reading the list…", "一覧を読み込み中…") : t("Add", "追加")}</button>
          <button type="button" className="secondary" disabled={!!working} onClick={() => setAdding(false)}>{t("Cancel", "キャンセル")}</button>
        </div>
      </form>}
      {canManage && !query && !sources.some((source) => source.repo.toLowerCase() === OFFICIAL.repo) && <ul className="ext-cards"><li>
        <Initial name={OFFICIAL.name} />
        <span className="pv-name">{t("Anthropic's official list", "Anthropic 公式の一覧")}<small>{OFFICIAL.repo}</small></span>
        <button type="button" className="secondary" disabled={!!working} aria-label={t("Show Anthropic's official list", "Anthropic 公式の一覧を表示")} onClick={() => void addSource(OFFICIAL.repo)}>{working === "source" ? t("Reading…", "読み込み中…") : t("Show", "表示")}</button>
      </li></ul>}
      {ownItems.length > 0 && <ul className="pv-list">
        {ownItems.map((item) => <li className="pv-row" key={item.id}><div className="pv-head">
          <Initial name={item.name} />
          <span className="pv-text"><span className="pv-name">{item.name}<small>{item.description || item.id}</small></span></span>
          {item.updateAvailable && <button type="button" className="secondary" disabled={!!working || !canManage} aria-label={t(`Update ${item.name}`, `${item.name} を更新`)} onClick={() => void changeCatalog(item, "update")}>{t("Update", "更新")}</button>}
          {item.installed
            ? <Switch label={t(`Load ${item.name}`, `${item.name} を読み込む`)} checked={item.enabled} disabled={!!working || !canManage} onChange={(on) => changeCatalog(item, on ? "enable" : "disable")} />
            : <button type="button" className="secondary" disabled={!!working || !canManage} aria-label={t(`Add ${item.name}`, `${item.name} を追加`)} onClick={() => void changeCatalog(item, "install")}>{working === item.id ? t("Adding…", "追加中…") : t("Add", "追加")}</button>}
        </div></li>)}
      </ul>}
      {items.length > 0 && <ul className="ext-cards">
        {items.slice(0, limit).map(({ source, item }) => <li key={`${source.id}/${item.name}`}>
          <Initial name={item.name} />
          <span className="pv-name">{item.name}<small>{item.installable ? item.description || source.name : t("Cannot be added here: it is not distributed from GitHub, or its entry is broken.", "ここでは追加できません。GitHub 以外で配布されているか、一覧の記載に誤りがあります。")}</small></span>
          <button type="button" className="secondary" disabled={!!working || !canManage || !item.installable} aria-label={t(`Add ${item.name}`, `${item.name} を追加`)} onClick={() => void install(source, item)}>{working === `${source.id}/${item.name}` ? t("Adding…", "追加中…") : t("Add", "追加")}</button>
        </li>)}
      </ul>}
      {items.length > limit && <button type="button" className="secondary ext-more" onClick={() => setLimit((count) => count + PAGE)}>{t(`Show more (${items.length - limit} left)`, `もっと表示（残り${items.length - limit}件）`)}</button>}
      {sources.length > 0 && <details className="ext-fold settings-disclosure">
        <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t(`Marketplaces (${sources.length})`, `入手先（${sources.length}件）`)}</summary>
        <ul className="ext-sources">{sources.map((source) => <li key={source.id}>
          <span className="pv-name">{source.name || source.repo}<small>{source.repo}</small></span>
          {canManage && <>
            <button type="button" className="icon" aria-label={t(`Read ${source.repo} again`, `${source.repo} を読み直す`)} disabled={!!working} onClick={() => void run(source.id, async () => { await json(`/plugins/sources/${encodeURIComponent(source.id)}/refresh`, "POST"); })}><RefreshCw size={14} aria-hidden="true" /></button>
            <button type="button" className="text-button" aria-label={t(`Remove ${source.repo}`, `${source.repo} を外す`)} disabled={!!working} onClick={() => void run(source.id, async () => { await json(`/plugins/sources/${encodeURIComponent(source.id)}`, "DELETE"); })}>{t("Remove", "外す")}</button>
          </>}
        </li>)}</ul>
      </details>}
      {query && !shown.length && !items.length && !ownItems.length && <p className="ext-empty" role="status">{t("Nothing matches.", "一致するものはありません。")}</p>}
    </section>

    {hooks.length > 0 && !query && <details className="ext-fold settings-disclosure">
      <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t(`Commands that run by themselves (${hooks.length})`, `自動で実行されるコマンド（${hooks.length}件）`)}</summary>
      <ul>{hooks.map((hook, index) => <li key={index}>{hook.when}{hook.from && ` · ${hook.from}`}<code>{hook.command}</code></li>)}</ul>
    </details>}
  </div>;
}
