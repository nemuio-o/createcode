import { useCallback, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Folder, Plus, Search } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { AddServerPage, OfferPage, ServerPage, useConnections } from "./connections";
import { AddButton, ExtensionItem, ExtensionPage, Fold, MoreMenu, Switch, Warnings } from "./ExtensionParts";
import { OFFICIAL, PluginOfferPage, PluginPage, SourcesPage, pluginLogo, usePluginContents, usePlugins } from "./plugins";
import type { InstalledPlugin } from "./plugins";
import { PublicResults, RegistryServerPage, RepoPage, ServerRepoPage, usePublicSearch } from "./found";
import type { FoundKind } from "./found";
import { RECOMMENDED_SERVERS, errorText, inFolder, isInside, knownService, matches } from "./extensionsModel";
import type { ExtensionView, MCPServer } from "./extensionsModel";

type HookEntry = { matcher: string; command: string; plugin: string };
type Hooks = { pre_tool: string[]; post_tool: string[]; pre_tool_hooks: HookEntry[]; post_tool_hooks: HookEntry[] };
type Skill = { Name: string; Description: string; Body: string; Path: string; origin: string; plugin: string };
type Filter = "all" | "connections" | "plugins" | "skills";
type Item = { id: string; node: ReactNode };

const FILTERS: Filter[] = ["all", "connections", "plugins", "skills"];
/** In "All", each group starts with this many; the rest opens under its own filter. */
const FEW = 6;
const PAGE = 24;
/** Anthropic's own skills, offered like the official plugin list. */
const OFFICIAL_SKILLS = { id: "anthropics~skills", repo: "anthropics/skills" };
/** Shown first of the official list, which is in order of name. */
const FEATURED = ["github", "figma", "code-review", "superpowers", "vercel", "stripe"];
const featured = (source: string, name: string) => source === OFFICIAL.id && FEATURED.includes(name);

/** Everything the agent can use besides its own tools: one list, and a page for each thing in it. */
export function Extensions({ cwd = "", onTry }: {
  /** The folder the settings are for; empty for the server's own. */
  cwd?: string;
  /** Writes a request into a new thread. */
  onTry?: (text: string) => void;
}) {
  const { t } = useI18n();
  const [filter, setFilter] = useState<Filter>("all");
  const [query, setQuery] = useState("");
  const [view, setView] = useState<ExtensionView>();
  const [limit, setLimit] = useState(PAGE);
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [installed, setInstalled] = useState<InstalledPlugin[]>([]);
  const [skills, setSkills] = useState<Skill[]>([]);
  const [hooks, setHooks] = useState<Hooks>();
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");
  const [canManage, setCanManage] = useState(false);
  const page = useRef<HTMLElement>(null);
  const from = useRef("");
  const folder = useRef(cwd);
  folder.current = cwd;

  const reload = useCallback(async () => {
    try {
      const [mcp, list, skillList, hookList, settings] = await Promise.all([
        json<{ servers: Record<string, MCPServer>; warnings?: string[] }>(inFolder("/mcp", cwd)),
        json<{ claude: InstalledPlugin[] }>(inFolder("/plugins", cwd)),
        json<{ items: Skill[] }>(inFolder("/skills", cwd)),
        json<Hooks>(inFolder("/hooks", cwd)),
        json<{ canEditUserConfig?: boolean }>("/settings"),
      ]);
      if (folder.current !== cwd) return;
      setServers(Object.values(mcp.servers || {}).sort((a, b) => a.name.localeCompare(b.name)));
      setWarnings(mcp.warnings || []);
      setInstalled([...(list.claude || [])].sort((a, b) => a.name.localeCompare(b.name) || a.dir.localeCompare(b.dir)));
      setSkills(skillList.items || []);
      setHooks({ pre_tool: hookList.pre_tool || [], post_tool: hookList.post_tool || [], pre_tool_hooks: hookList.pre_tool_hooks || [], post_tool_hooks: hookList.post_tool_hooks || [] });
      setCanManage(settings.canEditUserConfig === true);
      setError("");
      setLoaded(true);
    } catch (reason) {
      if (folder.current === cwd) setError(errorText(reason));
    }
  }, [cwd]);
  useEffect(() => { void reload(); }, [reload]);

  const show = useCallback((next?: ExtensionView) => setView(next), []);
  const connections = useConnections({ cwd, servers, reload, show });
  const plugins = usePlugins({ cwd, reload, show });
  const contents = usePluginContents();
  const outside = usePublicSearch();

  const open = (id: string, next: ExtensionView) => { from.current = id; connections.clearError(); plugins.clear(); setView(next); };
  const back = () => { connections.clearError(); plugins.clear(); setView(undefined); };
  // Back in the list, the focus returns to the thing that was open.
  const listed = !view;
  useEffect(() => {
    if (!listed || !from.current) return;
    const id = from.current;
    from.current = "";
    [...(page.current?.querySelectorAll<HTMLElement>("[data-ext-id]") ?? [])].find((item) => item.dataset.extId === id)?.focus();
  }, [listed]);
  const choose = (next: Filter) => { setFilter(next); setLimit(PAGE); };

  const searching = query.trim() !== "";
  const wants = (kind: Filter) => filter === "all" || filter === kind;
  const origin = (skill: Skill) => skill.plugin ? t(`Plugin ${skill.plugin}`, `プラグイン ${skill.plugin}`)
    : skill.origin === "native" ? "CreateCode" : skill.origin === "opencode" ? "opencode" : "Claude Code";
  const inProject = (server: MCPServer) => server.source === "createcode" || server.source === "claude-project";

  const serverItem = (server: MCPServer): Item => {
    const id = `server:${server.name}`;
    const known = knownService(server);
    const state = connections.state(server);
    const on = server.enabled && server.trusted;
    return { id, node: <ExtensionItem key={id} id={id} kind="connection" logo={known?.logo} name={server.name} tone={state.tone}
      detail={[state.text, known && t(`By ${known.maker}`, `提供元：${known.maker}`)].filter(Boolean).join(" · ")}
      onOpen={() => open(id, { page: "server", name: server.name })}
      action={canManage && <MoreMenu name={server.name} items={[
        { id: "use", label: on ? t("Turn off", "オフにする") : t("Turn on", "オンにする"), disabled: connections.busy, onSelect: () => void connections.toggle(server, !on) },
        ...(on ? [{ id: "check", label: t("Check connection", "接続を確認"), disabled: connections.busy, onSelect: () => void connections.check(server.name) }] : []),
        ...(server.native ? [{ id: "remove", label: t("Remove…", "削除…"), disabled: connections.busy, onSelect: () => open(id, { page: "server", name: server.name, ask: true }) }] : []),
      ]} />} /> };
  };
  const pluginItem = (plugin: InstalledPlugin): Item => {
    const id = `plugin:${plugin.name}`;
    return { id: `${id}:${plugin.dir}`, node: <ExtensionItem key={`${id}:${plugin.dir}`} id={id} kind="plugin" logo={pluginLogo(plugin.source, plugin.name)} name={plugin.name}
      detail={`${plugin.trusted ? t("On", "オン") : t("Off", "オフ")} · ${contents(plugin)}`}
      onOpen={() => open(id, { page: "plugin", name: plugin.name })}
      action={canManage && <MoreMenu name={plugin.name} items={[
        { id: "use", label: plugin.trusted ? t("Turn off", "オフにする") : t("Turn on", "オンにする"), disabled: !!plugins.working, onSelect: () => { from.current = id; void plugins.toggle(plugin, !plugin.trusted, false); } },
        ...(plugin.source ? [{ id: "remove", label: t("Remove…", "削除…"), disabled: !!plugins.working, onSelect: () => open(id, { page: "plugin", name: plugin.name, ask: true }) }] : []),
      ]} />} /> };
  };
  const skillItem = (skill: Skill): Item => {
    const id = `skill:${skill.Path}`;
    return { id, node: <ExtensionItem key={id} id={id} kind="skill" name={skill.Name} detail={skill.Description || origin(skill)} onOpen={() => open(id, { page: "skill", path: skill.Path })} /> };
  };

  const foundServers = wants("connections") ? servers.filter((server) => matches(query, server.name, server.url, server.command, knownService(server)?.maker)) : [];
  const foundPlugins = wants("plugins") ? installed.filter((plugin) => matches(query, plugin.name, plugin.description)) : [];
  const foundSkills = wants("skills") ? skills.filter((skill) => matches(query, skill.Name, skill.Description)) : [];
  const project = [
    ...foundServers.filter(inProject).map(serverItem),
    ...foundPlugins.filter((plugin) => isInside(plugin.dir, cwd)).map(pluginItem),
    ...foundSkills.filter((skill) => !skill.plugin && isInside(skill.Path, cwd)).map(skillItem),
  ];
  const added: { kind: Filter; title: string; items: Item[] }[] = [
    { kind: "connections" as const, title: t("Connections", "接続"), items: foundServers.filter((server) => !inProject(server)).map(serverItem) },
    { kind: "plugins" as const, title: t("Plugins", "プラグイン"), items: foundPlugins.filter((plugin) => !isInside(plugin.dir, cwd)).map(pluginItem) },
    { kind: "skills" as const, title: t("Skills", "スキル"), items: foundSkills.filter((skill) => skill.plugin || !isInside(skill.Path, cwd)).map(skillItem) },
  ].filter((group) => group.items.length > 0);

  const offers = canManage && wants("connections") ? connections.offers.filter((offer) => matches(query, offer.name, offer.maker, ...offer.description)).map((offer): Item => {
    const id = `known:${offer.name}`;
    return { id, node: <ExtensionItem key={id} id={id} kind="connection" logo={offer.logo} name={offer.name} detail={t(...offer.description)} onOpen={() => open(id, { page: "known", name: offer.name })}
      action={<AddButton name={offer.name} disabled={connections.busy} onAdd={() => { from.current = id; connections.choose(offer); }} />} /> };
  }) : [];
  const offered = (skill: boolean) => canManage && wants(skill ? "skills" : "plugins") ? plugins.sources.flatMap((source) => source.plugins.filter((item) => !item.installed && (item.kind === "skill") === skill && matches(query, item.name, item.description, item.category, item.author)).sort((a, b) => Number(featured(source.id, b.name)) - Number(featured(source.id, a.name))).map((item): Item => {
    const id = `offer:${source.id}/${item.name}`;
    return { id, node: <ExtensionItem key={id} id={id} kind={skill ? "skill" : "plugin"} logo={skill ? undefined : pluginLogo(source.id, item.name)} name={item.name} detail={item.installable ? item.description || source.name : t("Cannot be added here", "ここでは追加できません")} onOpen={() => open(id, { page: "offer", source: source.id, name: item.name })}
      action={item.installable && <AddButton name={item.name} busy={plugins.working === `${source.id}/${item.name}`} disabled={!!plugins.working} onAdd={() => void plugins.install(source, item)} />} /> };
  })) : [];
  const market = offered(false);
  const marketSkills = offered(true);
  const skillsShown = plugins.sources.some((source) => source.id === OFFICIAL_SKILLS.id);
  const kinds: FoundKind[] = filter === "all" ? ["connections", "servers", "plugins", "skills"] : filter === "connections" ? ["connections", "servers"] : [filter];
  const own = wants("plugins") ? plugins.catalog.filter((item) => matches(query, item.name, item.description)) : [];
  const officialShown = plugins.sources.some((source) => source.id === OFFICIAL.id);

  const before = t("Before a tool", "ツールの前");
  const after = t("After a tool", "ツールの後");
  const hookRows = hooks && wants("plugins") && !searching ? [
    ...hooks.pre_tool.map((command) => ({ when: before, from: "", command })),
    ...hooks.post_tool.map((command) => ({ when: after, from: "", command })),
    ...hooks.pre_tool_hooks.map((hook) => ({ when: before, from: hook.plugin, command: hook.command })),
    ...hooks.post_tool_hooks.map((hook) => ({ when: after, from: hook.plugin, command: hook.command })),
  ] : [];

  /** One group: a few of it under "All", more with each press under its own filter. */
  const group = (kind: Filter, title: string, items: Item[], action?: ReactNode) => {
    const short = filter === "all" && !searching;
    const count = short ? FEW : limit;
    return <div className="ext-group" key={`${kind}-${title}`} role="group" aria-label={title}>
      {filter === "all" && <div className="ext-group-head"><h5>{title}</h5>{action}</div>}
      <ul className="ext-items">{items.slice(0, count).map((item) => item.node)}</ul>
      {items.length > count && <button type="button" className="text-button ext-all" onClick={() => {
        if (!short) { setLimit((value) => value + PAGE); return; }
        choose(kind);
        page.current?.querySelector<HTMLElement>(`[data-filter="${kind}"]`)?.focus();
      }}>{short ? t(`Show all ${items.length}`, `${items.length}件をすべて表示`) : t(`Show more (${items.length - count} left)`, `もっと表示（残り${items.length - count}件）`)}</button>}
    </div>;
  };

  const body = (): ReactNode => {
    if (view?.page === "server") {
      const server = servers.find((item) => item.name === view.name);
      if (server) return <ServerPage key={server.name} server={server} ask={!!view.ask} cwd={cwd} canManage={canManage} connections={connections} onBack={back} onTry={onTry} />;
    } else if (view?.page === "known") {
      const offer = RECOMMENDED_SERVERS.find((item) => item.name === view.name);
      if (offer) return <OfferPage key={offer.name} offer={offer} canManage={canManage} connections={connections} onBack={back} />;
    } else if (view?.page === "add") {
      return <AddServerPage key={view.known ?? ""} known={RECOMMENDED_SERVERS.find((item) => item.name === view.known)} connections={connections} onBack={back} />;
    } else if (view?.page === "plugin") {
      const plugin = installed.find((item) => item.name === view.name);
      if (plugin) return <PluginPage key={plugin.name} plugin={plugin} ask={!!view.ask} canManage={canManage} plugins={plugins} onBack={back} />;
    } else if (view?.page === "offer") {
      const source = plugins.sources.find((item) => item.id === view.source);
      const item = source?.plugins.find((entry) => entry.name === view.name);
      if (source && item) return <PluginOfferPage key={`${source.id}/${item.name}`} source={source} item={item} canManage={canManage} plugins={plugins} onBack={back} />;
    } else if (view?.page === "source") {
      return <SourcesPage canManage={canManage} plugins={plugins} onBack={back} />;
    } else if (view?.page === "found") {
      return <RegistryServerPage key={view.server.id} server={view.server} servers={servers} canManage={canManage} connections={connections} onBack={back} />;
    } else if (view?.page === "repo") {
      return <RepoPage key={view.repo.repo} repo={view.repo} installed={installed.map((item) => item.name)} canManage={canManage} plugins={plugins} onBack={back} onOpenInstalled={(name) => show({ page: "plugin", name })} />;
    } else if (view?.page === "server-repo") {
      return <ServerRepoPage key={view.repo.repo} repo={view.repo} servers={servers} canManage={canManage} connections={connections} onBack={back} onAddOwn={() => show({ page: "add" })} />;
    } else if (view?.page === "skill") {
      const skill = skills.find((item) => item.Path === view.path);
      if (skill) return <ExtensionPage key={skill.Path} title={skill.Name} kind="skill" meta={t(`Skill · ${origin(skill)}`, `スキル・${origin(skill)}`)} onBack={back}
        action={onTry && <button type="button" className="secondary" onClick={() => onTry(t(`Use the skill ${skill.Name}: `, `スキル ${skill.Name} を使って、`))}>{t("Use in a new thread", "新しいスレッドで使う")}</button>}>
        {skill.Description && <p className="ext-lead">{skill.Description}</p>}
        <textarea className="ext-skill-body" readOnly rows={14} aria-label={t(`Contents of ${skill.Name}`, `${skill.Name} の内容`)} value={skill.Body} />
        <dl className="ext-facts"><dt>{t("File", "ファイル")}</dt><dd>{skill.Path}</dd></dl>
      </ExtensionPage>;
    }
    if (view) return <ExtensionPage title={t("Not found", "見つかりません")} onBack={back}><p className="pv-note">{t("It is no longer there.", "すでになくなっています。")}</p></ExtensionPage>;

    const marketplaces = <button type="button" className="text-button" data-ext-id="sources" onClick={() => open("sources", { page: "source" })}>{t("Marketplaces", "入手先")}</button>;
    const nothing = !project.length && !added.length && !offers.length && !market.length && !marketSkills.length && !own.length;
    return <>
      {project.length > 0 && <section aria-labelledby="ext-project"><h4 id="ext-project">{t("This project", "このプロジェクト")}</h4><ul className="ext-items">{project.map((item) => item.node)}</ul></section>}
      {(added.length > 0 || !searching) && <section aria-labelledby="ext-added">
        <div className="ext-group-head"><h4 id="ext-added">{t("Added", "追加済み")}</h4>
          {canManage && wants("connections") && <button type="button" className="secondary" data-ext-id="add" onClick={() => open("add", { page: "add" })}><Plus size={14} aria-hidden="true" />{t("Add your own", "自分で追加")}</button>}</div>
        {added.map((entry) => group(entry.kind, entry.title, entry.items))}
        {!added.length && <p className="pv-note">{filter === "skills"
          ? t("No skills yet. Add a plugin that has some, or put them into .claude/skills or .createcode/skills.", "スキルはまだありません。スキルを含むプラグインを追加するか、.claude/skills か .createcode/skills に置いてください。")
          : t("Nothing yet. Choose from the list below.", "まだありません。下の一覧から選んでください。")}</p>}
        {wants("connections") && !searching && <Warnings items={warnings} label={t("Notices about server settings", "サーバー設定についての注意")} />}
      </section>}
      {(offers.length > 0 || own.length > 0 || market.length > 0 || marketSkills.length > 0 || (canManage && (wants("plugins") || wants("skills")) && !searching)) && <section aria-labelledby="ext-find">
        <div className="ext-group-head"><h4 id="ext-find">{t("Find more", "見つける")}</h4>{(filter === "plugins" || filter === "skills") && canManage && marketplaces}</div>
        {offers.length > 0 && group("connections", t("Connections", "接続"), offers)}
        {own.length > 0 && <div className="ext-group" role="group" aria-label={t("Your own list", "自分の一覧")}><div className="ext-group-head"><h5>{t("Your own list", "自分の一覧")}</h5></div><ul className="ext-items">
          {own.map((item) => <li className="ext-item" key={item.id}>
            <span className="pv-name">{item.name}<small>{item.description || item.id}</small></span>
            {item.updateAvailable && <button type="button" className="secondary" disabled={!!plugins.working || !canManage} aria-label={t(`Update ${item.name}`, `${item.name} を更新`)} onClick={() => void plugins.changeCatalog(item, "update")}>{t("Update", "更新")}</button>}
            {item.installed
              ? <Switch label={t(`Load ${item.name}`, `${item.name} を読み込む`)} checked={item.enabled} disabled={!!plugins.working || !canManage} onChange={(on) => plugins.changeCatalog(item, on ? "enable" : "disable")} />
              : <AddButton name={item.name} busy={plugins.working === item.id} disabled={!!plugins.working || !canManage} onAdd={() => void plugins.changeCatalog(item, "install")} />}
          </li>)}
        </ul></div>}
        {canManage && wants("plugins") && (market.length > 0 || !searching) && group("plugins", t("Plugins", "プラグイン"), market, filter === "all" && marketplaces)}
        {canManage && wants("plugins") && !searching && !officialShown && <div className="ext-offer">
          <p className="pv-note">{t("Anthropic publishes a list of plugins for code review, design, databases, and more. It is read from GitHub.", "Anthropic が、レビュー、デザイン、データベースなどのプラグイン一覧を公開しています。GitHub から読み込みます。")}</p>
          <button type="button" className="secondary" disabled={!!plugins.working} onClick={() => void plugins.addSource(OFFICIAL.repo)}>{plugins.working === "source" ? t("Reading the list…", "一覧を読み込み中…") : t("Show the official list", "公式の一覧を表示")}</button>
        </div>}
        {marketSkills.length > 0 && group("skills", t("Skills", "スキル"), marketSkills)}
        {canManage && filter === "skills" && !searching && !skillsShown && <div className="ext-offer">
          <p className="pv-note">{t("Anthropic publishes skills for documents, spreadsheets, design, and more. They are read from GitHub.", "Anthropic が、文書、表計算、デザインなどのスキルを公開しています。GitHub から読み込みます。")}</p>
          <button type="button" className="secondary" disabled={!!plugins.working} onClick={() => void plugins.addSource(OFFICIAL_SKILLS.repo)}>{plugins.working === "source" ? t("Reading the list…", "一覧を読み込み中…") : t("Show Anthropic's skills", "Anthropic のスキルを表示")}</button>
        </div>}
      </section>}
      {hookRows.length > 0 && <Fold title={t(`Commands that run by themselves (${hookRows.length})`, `自動で実行されるコマンド（${hookRows.length}件）`)}>
        <ul>{hookRows.map((hook, index) => <li key={index}>{hook.when}{hook.from && ` · ${hook.from}`}<code>{hook.command}</code></li>)}</ul>
      </Fold>}
      {searching && nothing && <p className="pv-note" role="status">{canManage ? t("Nothing here matches.", "この画面にあるものには、一致するものがありません。") : t("Nothing matches.", "一致するものはありません。")}</p>}
      {searching && canManage && <PublicResults query={query} kinds={kinds} search={outside} servers={servers}
        onOpenServer={(server) => open(`found:${server.id}`, { page: "found", server })} onOpenRepo={(repo, id, kind) => open(id, { page: kind === "servers" ? "server-repo" : "repo", repo })} />}
    </>;
  };

  const labels: Record<Filter, string> = { all: t("All", "すべて"), connections: t("Connections", "接続"), plugins: t("Plugins", "プラグイン"), skills: t("Skills", "スキル") };
  const folderName = cwd.split(/[\\/]/).filter(Boolean).at(-1);
  // Things the user added hold everywhere; what a folder or another app defines is allowed per folder.
  const everywhere = view?.page === "server" ? servers.find((item) => item.name === view.name)?.source === "createcode-user"
    : view?.page === "plugin" ? !!installed.find((item) => item.name === view.name)?.shared : undefined;
  const scopeNote = everywhere === undefined ? null : <p className="pv-note ext-folder" title={everywhere ? undefined : cwd || undefined}><Folder size={14} aria-hidden="true" />{everywhere
    ? t("On and off apply in every folder.", "オンとオフは、すべてのフォルダに効きます。")
    : folderName ? t(`On and off apply to the folder ${folderName} only.`, `オンとオフは、フォルダ ${folderName} だけに効きます。`)
      : t("On and off apply only to threads without a folder.", "オンとオフは、フォルダを選んでいないスレッドだけに効きます。")}</p>;
  return <section ref={page} className="extensions" aria-label={t("MCP and plugins", "MCPとプラグイン")}>
    {connections.dialog}
    {!view && <div className="ext-top">
      <label className="ext-search"><Search size={14} aria-hidden="true" />
        <input type="search" aria-label={t("Search connections, plugins, and skills", "接続・プラグイン・スキルを検索")} placeholder={t("Search", "検索")} value={query} maxLength={120} onChange={(event) => { setQuery(event.target.value); setLimit(PAGE); }}
          onKeyDown={(event) => { if (event.key === "Enter" && !event.nativeEvent.isComposing && canManage && loaded) void outside.search(query, kinds); }} />
      </label>
      <div className="ext-filters" role="group" aria-label={t("Kind", "種類")}>
        {FILTERS.map((item) => <button key={item} type="button" data-filter={item} aria-pressed={filter === item} onClick={() => choose(item)}>{labels[item]}</button>)}
      </div>
    </div>}
    {error && <div className="pv-actions" role="alert"><p className="pv-result">{t("Could not load this page.", "この画面を読み込めませんでした。")} {error}</p><button type="button" className="secondary" onClick={() => void reload()}>{t("Try again", "もう一度")}</button></div>}
    {loaded && !canManage && <p className="pv-note" role="status">{t("Only an administrator of this server can make changes here.", "変更できるのは、このサーバーの管理者だけです。")}</p>}
    {connections.error && <p className="pv-result" role="alert">{connections.error}</p>}
    {plugins.error && <p className="pv-result" role="alert">{plugins.error}</p>}
    {plugins.notice && <p className="pv-result" role="status">{plugins.notice}</p>}
    {loaded ? body() : !error && <p className="pv-note" role="status">{t("Loading…", "読み込み中…")}</p>}
    {scopeNote}
  </section>;
}
