import { useCallback, useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { APIError, json } from "../../api";
import { openExternalURL } from "../../externalURL";
import { useI18n } from "../../i18n";
import { ConfirmRemove, ExtensionPage, Fold, Switch, Warnings } from "./ExtensionParts";
import { errorText, inFolder } from "./extensionsModel";
import type { ExtensionView } from "./extensionsModel";
import { OFFICIAL_PLUGIN_LOGOS } from "./serviceLogos";

export type InstalledPlugin = {
  name: string;
  description: string;
  version: string;
  dir: string;
  trusted: boolean;
  /** Added by the user to CreateCode: on and off hold in every folder. */
  shared?: boolean;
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
export type SourcePlugin = { name: string; description: string; category: string; author: string; version: string; homepage: string; installable: boolean; reason: string; installed: boolean; /** "skill": one skill, added as a plugin that holds only it. */ kind?: "" | "skill" };
export type PluginSource = { id: string; repo: string; name: string; owner: string; updatedAt: string; plugins: SourcePlugin[] };
export type CatalogPlugin = { id: string; name: string; version: string; description: string; installed: boolean; enabled: boolean; installedVersion?: string; updateAvailable: boolean };
export type Plugins = ReturnType<typeof usePlugins>;

/** Offered, never fetched before it is chosen. */
export const OFFICIAL = { id: "anthropics~claude-plugins-official", repo: "anthropics/claude-plugins-official" };

/** Only the official list gets logos: in any other, a name says nothing about who made the plugin. */
export const pluginLogo = (source: string | undefined, name: string) => source === OFFICIAL.id ? OFFICIAL_PLUGIN_LOGOS[name.toLowerCase()] : undefined;

/** Plugins and the marketplaces they come from: their state, and every change to them. */
export function usePlugins({ cwd, reload, show }: { cwd: string; reload: () => Promise<void>; show: (view?: ExtensionView) => void }) {
  const { t } = useI18n();
  const [sources, setSources] = useState<PluginSource[]>([]);
  const [catalog, setCatalog] = useState<CatalogPlugin[]>([]);
  const [working, setWorking] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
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
  const installPath = (source: string, name: string) => inFolder(`/plugins/sources/${encodeURIComponent(source)}/plugins/${encodeURIComponent(name)}/install`, cwd);

  const setUsed = (plugin: InstalledPlugin, on: boolean) => run(plugin.name, async () => {
    try {
      await json(inFolder("/plugins", cwd), "PUT", { name: plugin.name, trusted: on, ...(on && plugin.digest ? { digest: plugin.digest } : {}) });
    } catch (reason) {
      if (reason instanceof APIError && reason.status === 409) throw new Error(t(`${plugin.name} changed since this list was loaded. Look at it again before turning it on.`, `${plugin.name} の中身が変わりました。もう一度確認してからオンにしてください。`));
      throw reason;
    }
  });
  return {
    sources, catalog, working, error, notice,
    clear: () => { setError(""); setNotice(""); },
    /** `seen`: its page is open, so what it runs is on screen. */
    toggle: (plugin: InstalledPlugin, on: boolean, seen: boolean) => {
      if (on && !seen && (plugin.hasHooks || plugin.hasMCPServers)) {
        show({ page: "plugin", name: plugin.name });
        setNotice(t(`${plugin.name} can run commands. Look at them, then turn it on.`, `${plugin.name} はコマンドを実行できます。内容を見てからオンにしてください。`));
        return;
      }
      return setUsed(plugin, on);
    },
    addSource: (repo: string) => run("source", async () => {
      await json("/plugins/sources", "POST", { repo: repo.trim() });
      show();
    }),
    readSource: (source: PluginSource) => run(source.id, async () => { await json(`/plugins/sources/${encodeURIComponent(source.id)}/refresh`, "POST"); }),
    removeSource: (source: PluginSource) => run(source.id, async () => { await json(`/plugins/sources/${encodeURIComponent(source.id)}`, "DELETE"); }),
    /** A repository that was only looked at so far is saved first, so that it can be read again for updates. */
    install: (source: PluginSource, item: SourcePlugin) => run(`${source.id}/${item.name}`, async () => {
      if (!sources.some((entry) => entry.id === source.id)) {
        await json("/plugins/sources", "POST", { repo: source.repo }).catch((reason) => { if (!(reason instanceof APIError && reason.status === 409)) throw reason; });
      }
      await json(installPath(source.id, item.name), "POST");
      await reload();
      show({ page: "plugin", name: item.name });
      return t(`${item.name} was added. It is off: look at what is inside, then turn it on.`, `${item.name} を追加しました。まだオフです。中身を見てからオンにしてください。`);
    }, (lists) => lists.sources.some((entry) => entry.id === source.id && entry.plugins.some((plugin) => plugin.name === item.name && plugin.installed))),
    /** Reads the list again, then replaces the files. Changed files end the approval, so it has to be turned on again. */
    update: (plugin: InstalledPlugin) => run(plugin.name, async () => {
      await json(`/plugins/sources/${encodeURIComponent(plugin.source ?? "")}/refresh`, "POST");
      const now = await json<InstalledPlugin>(installPath(plugin.source ?? "", plugin.name), "POST");
      if (now.digest === plugin.digest) return t(`${plugin.name} is up to date.`, `${plugin.name} は最新です。`);
      return plugin.trusted
        ? t(`${plugin.name} was updated and is off. Look at what changed, then turn it on.`, `${plugin.name} を更新し、オフにしました。中身を見てからオンにしてください。`)
        : t(`${plugin.name} was updated.`, `${plugin.name} を更新しました。`);
    }),
    uninstall: (plugin: InstalledPlugin) => run(plugin.name, async () => {
      await json(installPath(plugin.source ?? "", plugin.name), "DELETE");
      show();
    }),
    changeCatalog: (item: CatalogPlugin, action: "install" | "update" | "enable" | "disable") => run(item.id, async () => {
      await json(`/plugins/marketplace/${encodeURIComponent(item.id)}/${action}`, "POST", undefined, { "Idempotency-Key": crypto.randomUUID() });
    }, (lists) => {
      const now = lists.catalog.find((entry) => entry.id === item.id);
      return !!now && (action === "install" ? now.installed : action === "update" ? !now.updateAvailable : now.enabled === (action === "enable"));
    }),
  };
}

/** What a plugin brings, in a few words. */
export function usePluginContents() {
  const { t } = useI18n();
  return (plugin: InstalledPlugin) => [
    plugin.skills && t(`${plugin.skills} skill${plugin.skills === 1 ? "" : "s"}`, `スキル${plugin.skills}`),
    plugin.commands && t(`${plugin.commands} command${plugin.commands === 1 ? "" : "s"}`, `コマンド${plugin.commands}`),
    plugin.agents && t(`${plugin.agents} agent${plugin.agents === 1 ? "" : "s"}`, `エージェント${plugin.agents}`),
    plugin.hasHooks && t("hooks", "フック"),
    plugin.hasMCPServers && "MCP",
  ].filter(Boolean).join(t(", ", "、")) || t("Nothing CreateCode can use", "CreateCode で使えるものはありません");
}

export function PluginPage({ plugin, ask, canManage, plugins, onBack }: { plugin: InstalledPlugin; ask: boolean; canManage: boolean; plugins: Plugins; onBack: () => void }) {
  const { t } = useI18n();
  const contents = usePluginContents();
  const [asking, setAsking] = useState(ask);
  const { working } = plugins;
  const inside = ([
    [t("Skills", "スキル"), plugin.skillNames],
    [t("Commands", "コマンド"), plugin.commandNames],
    [t("Agents", "エージェント"), plugin.agentNames],
    [t("MCP servers", "MCPサーバー"), plugin.mcpServers],
  ] as const).filter(([, names]) => !!names?.length);
  return <ExtensionPage title={plugin.name} kind="plugin" logo={pluginLogo(plugin.source, plugin.name)} meta={`${plugin.trusted ? t("On", "オン") : t("Off", "オフ")} · ${contents(plugin)}`} onBack={onBack}
    action={<Switch label={t(`Use ${plugin.name}`, `${plugin.name} を使う`)} checked={plugin.trusted} disabled={!!working || !canManage} onChange={(on) => plugins.toggle(plugin, on, true)} />}>
    {plugin.description && <p className="ext-lead">{plugin.description}</p>}
    {(inside.length > 0 || !!plugin.hookCommands?.length) && <section aria-labelledby="ext-inside">
      <h5 id="ext-inside">{t("What is inside", "含まれるもの")}</h5>
      <dl className="ext-facts">
        {inside.map(([label, names]) => <div key={label}><dt>{label}</dt><dd>{names!.join(", ")}</dd></div>)}
        {!!plugin.hookCommands?.length && <div><dt>{t("Commands it runs", "実行するコマンド")}</dt><dd>{plugin.hookCommands.map((command, at) => <code key={at}>{command}</code>)}</dd></div>}
      </dl>
    </section>}
    <Warnings items={plugin.warnings} label={t("Notices", "注意")} />
    <Fold title={t("File details", "ファイルの詳細")}>
      <dl className="ext-facts">
        <dt>{t("Folder", "フォルダ")}</dt><dd>{plugin.dir}</dd>
        {plugin.version && <><dt>{t("Version", "バージョン")}</dt><dd>{plugin.version}</dd></>}
        {plugin.source && <><dt>{t("From", "入手元")}</dt><dd>{plugin.source.replace("~", "/")}</dd></>}
      </dl>
    </Fold>
    {canManage && plugin.source && (asking
      ? <ConfirmRemove name={plugin.name} text={t("Its files are deleted from this server.", "ファイルをこのサーバーから削除します。")} busy={!!working} onRemove={() => void plugins.uninstall(plugin)} onCancel={() => setAsking(false)} />
      : <div className="pv-actions">
        {plugins.sources.some((source) => source.id === plugin.source) && <button type="button" className="secondary" disabled={!!working} onClick={() => void plugins.update(plugin)}>{working === plugin.name ? t("Working…", "処理中…") : t("Check for an update", "更新を確認")}</button>}
        <button type="button" className="text-button pv-remove" disabled={!!working} onClick={() => setAsking(true)}>{t("Remove…", "削除…")}</button>
      </div>)}
  </ExtensionPage>;
}

/** A plugin of a marketplace before it is added. */
export function PluginOfferPage({ source, item, canManage, plugins, onBack }: { source: PluginSource; item: SourcePlugin; canManage: boolean; plugins: Plugins; onBack: () => void }) {
  const { t } = useI18n();
  const adding = plugins.working === `${source.id}/${item.name}`;
  return <ExtensionPage title={item.name} kind={item.kind === "skill" ? "skill" : "plugin"} logo={item.kind === "skill" ? undefined : pluginLogo(source.id, item.name)} meta={[item.kind === "skill" ? t("Skill", "スキル") : t("Plugin", "プラグイン"), item.author && t(`By ${item.author}`, `提供元：${item.author}`)].filter(Boolean).join(" · ")} onBack={onBack}
    action={canManage && item.installable && <button type="button" className="primary" aria-label={t(`Add ${item.name}`, `${item.name} を追加`)} disabled={!!plugins.working} onClick={() => void plugins.install(source, item)}>{adding ? t("Adding…", "追加中…") : t("Add", "追加")}</button>}>
    {item.description && <p className="ext-lead">{item.description}</p>}
    <p className="pv-note">{item.installable
      ? t("Adding only downloads its files. Nothing runs until you have looked inside and turned it on.", "追加ではファイルを取り込むだけです。中身を見てオンにするまで、何も動きません。")
      : t("Cannot be added here: it is not distributed from GitHub, or its entry is broken.", "ここでは追加できません。GitHub 以外で配布されているか、一覧の記載に誤りがあります。")}</p>
    <dl className="ext-facts">
      <dt>{t("From", "入手元")}</dt><dd>{source.repo}</dd>
      {item.category && <><dt>{t("Category", "分類")}</dt><dd>{item.category}</dd></>}
      {item.version && <><dt>{t("Version", "バージョン")}</dt><dd>{item.version}</dd></>}
    </dl>
    {/^https:\/\//.test(item.homepage) && <div className="pv-actions"><button type="button" className="secondary" onClick={() => openExternalURL(item.homepage)}>{t("Open its website", "公式サイトを開く")}</button></div>}
  </ExtensionPage>;
}

/** Marketplaces: add one, read one again, or take one off. */
export function SourcesPage({ canManage, plugins, onBack }: { canManage: boolean; plugins: Plugins; onBack: () => void }) {
  const { t } = useI18n();
  const [repo, setRepo] = useState("");
  const { sources, working } = plugins;
  return <ExtensionPage title={t("Marketplaces", "プラグインの入手先")} onBack={onBack}>
    {canManage && <form className="pv-form ext-form" aria-label={t("Add a marketplace", "入手先を追加")} onSubmit={(event) => { event.preventDefault(); if (repo.trim()) void plugins.addSource(repo); }}>
      <label className="pv-field">{t("GitHub repository", "GitHub リポジトリ")}
        <input autoComplete="off" spellCheck={false} placeholder="owner/repository" value={repo} disabled={!!working} onChange={(event) => setRepo(event.target.value)} />
      </label>
      <p className="pv-note">{t("A public repository with Claude Code plugins or skills. Add only ones you trust.", "Claude Code のプラグインかスキルがある公開リポジトリです。信頼できるものだけを追加してください。")}</p>
      <div className="pv-actions"><button type="submit" className="primary" disabled={!!working || !repo.trim()}>{working === "source" ? t("Reading the list…", "一覧を読み込み中…") : t("Add", "追加")}</button></div>
    </form>}
    {sources.length > 0 && <ul className="ext-sources">{sources.map((source) => <li key={source.id}>
      <span className="pv-name">{source.name || source.repo}<small>{t(`${source.repo} · ${source.plugins.length} entries`, `${source.repo}・${source.plugins.length}件`)}</small></span>
      {canManage && <>
        <button type="button" className="icon" aria-label={t(`Read ${source.repo} again`, `${source.repo} を読み直す`)} title={t("Read again", "読み直す")} disabled={!!working} onClick={() => void plugins.readSource(source)}><RefreshCw size={14} aria-hidden="true" /></button>
        <button type="button" className="text-button" aria-label={t(`Remove ${source.repo}`, `${source.repo} を外す`)} disabled={!!working} onClick={() => void plugins.removeSource(source)}>{t("Remove", "外す")}</button>
      </>}
    </li>)}</ul>}
  </ExtensionPage>;
}
