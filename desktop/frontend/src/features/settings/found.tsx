import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Globe } from "lucide-react";
import { APIError, json } from "../../api";
import { openExternalURL } from "../../externalURL";
import { useI18n } from "../../i18n";
import type { Connections } from "./connections";
import { AddButton, ExtensionItem, ExtensionPage } from "./ExtensionParts";
import type { Plugins, PluginSource, SourcePlugin } from "./plugins";
import { authorizationValue, errorText, joinCommand, serverName, splitCommand } from "./extensionsModel";
import type { GitHubRepo, MCPServer, NewServer, RegistryServer } from "./extensionsModel";

/** "servers" are the repositories with an MCP server; "connections" the entries of the registry. */
export type FoundKind = "connections" | "servers" | "plugins" | "skills";
type Found = { connections?: RegistryServer[]; servers?: GitHubRepo[]; plugins?: GitHubRepo[]; skills?: GitHubRepo[] };
type Failure = { kind: FoundKind; busy: boolean; text: string };

const PATHS: Record<FoundKind, (words: string) => string> = {
  connections: (words) => `/mcp-registry?q=${words}`,
  servers: (words) => `/plugins/github?kind=connections&q=${words}`,
  plugins: (words) => `/plugins/github?kind=plugins&q=${words}`,
  skills: (words) => `/plugins/github?kind=skills&q=${words}`,
};

/** Search outside this server. It runs only when asked: the words leave the computer. */
export function usePublicSearch() {
  const [words, setWords] = useState("");
  const [found, setFound] = useState<Found>({});
  const [failures, setFailures] = useState<Failure[]>([]);
  const [searching, setSearching] = useState(false);
  // Kept here so that the list is as it was when coming back from an entry.
  const [whole, setWhole] = useState<FoundKind[]>([]);
  const turn = useRef(0);
  useEffect(() => () => { turn.current = -1; }, []);

  const search = async (text: string, kinds: FoundKind[]) => {
    const next = text.trim();
    if (!next) return;
    const mine = ++turn.current;
    const known = next === words ? found : {};
    const wanted = kinds.filter((kind) => !known[kind]);
    if (next !== words) setWhole([]);
    setWords(next);
    setFound(known);
    setFailures([]);
    setSearching(true);
    await Promise.all(wanted.map(async (kind) => {
      try {
        const { items } = await json<{ items: never[] }>(PATHS[kind](encodeURIComponent(next)));
        if (turn.current === mine) setFound((all) => ({ ...all, [kind]: items ?? [] }));
      } catch (reason) {
        if (turn.current === mine) setFailures((all) => [...all, { kind, busy: reason instanceof APIError && reason.status === 429, text: errorText(reason) }]);
      }
    }));
    if (turn.current === mine) setSearching(false);
  };
  return { words, found, failures, searching, search, whole, showWhole: (kind: FoundKind) => setWhole((value) => [...value, kind]) };
}

const FEW = 6;

function repoMeta(repo: GitHubRepo, t: (en: string, ja: string) => string, language: string): string {
  const owner = repo.repo.split("/")[0];
  return t(`GitHub · By ${owner} · ${repo.stars.toLocaleString(language)} stars`, `GitHub・提供元：${owner}・スター${repo.stars.toLocaleString(language)}`);
}

/** Results from outside, below what is already here. */
export function PublicResults({ query, kinds, search, servers, onOpenServer, onOpenRepo }: {
  query: string; kinds: FoundKind[]; search: ReturnType<typeof usePublicSearch>; servers: MCPServer[];
  onOpenServer: (server: RegistryServer) => void; onOpenRepo: (repo: GitHubRepo, id: string, kind: FoundKind) => void;
}) {
  const { t } = useI18n();
  const words = query.trim();
  const current = search.words === words;
  const done = current && kinds.every((kind) => search.found[kind] || search.failures.some((item) => item.kind === kind));
  const places = [kinds.includes("connections") && t("the MCP registry", "MCPレジストリ"), kinds.some((kind) => kind !== "connections") && "GitHub"].filter(Boolean).join(t(" and ", "と"));
  const titles: Record<FoundKind, string> = { connections: t("Connections in the MCP registry", "MCPレジストリの接続"), servers: t("Repositories with MCP servers", "MCPサーバーのあるリポジトリ"), plugins: t("Repositories with plugins", "プラグインのあるリポジトリ"), skills: t("Repositories with skills", "スキルのあるリポジトリ") };
  const used = new Set(servers.flatMap((server) => server.url ? [server.url.replace(/\/$/, "")] : []));
  // A repository already shown through its entry in the registry is not repeated.
  const listed = new Set((search.found.connections ?? []).filter((server) => server.url || server.command).map((server) => /^https:\/\/github\.com\/([^/]+\/[^/#?]+)/.exec(server.homepage ?? "")?.[1].replace(/\.git$/, "").toLowerCase()));

  const rows = (kind: FoundKind): ReactNode[] => kind === "connections"
    ? (search.found.connections ?? []).map((server) => {
      const here = !!server.url && used.has(server.url.replace(/\/$/, ""));
      const id = `found:${server.id}`;
      return <ExtensionItem key={id} id={id} kind="connection" name={server.name} stars={server.stars}
        detail={[here ? t("Added", "追加済み") : !server.url && !server.command ? t("Cannot be added here", "ここでは追加できません") : t(`By ${server.publisher}`, `提供元：${server.publisher}`), server.description].filter(Boolean).join(" · ")}
        onOpen={() => onOpenServer(server)} />;
    })
    : (search.found[kind] ?? []).filter((repo) => kind !== "servers" || !listed.has(repo.repo.toLowerCase())).map((repo) => {
      const id = `repo:${kind}:${repo.repo}`;
      return <ExtensionItem key={id} id={id} kind={kind === "servers" ? "connection" : kind === "plugins" ? "plugin" : "skill"} name={repo.repo.split("/")[1]} stars={repo.stars}
        detail={[t(`By ${repo.repo.split("/")[0]}`, `提供元：${repo.repo.split("/")[0]}`), repo.description].filter(Boolean).join(" · ")} onOpen={() => onOpenRepo(repo, id, kind)} />;
    });

  return <section aria-labelledby="ext-public" aria-busy={search.searching || undefined}>
    <h4 id="ext-public">{t("Published by others", "公開されているもの")}</h4>
    {!done && <div className="ext-offer">
      <p className="pv-note">{t(`Looks in ${places}. Only the words you typed are sent.`, `${places}で探します。送るのは入力した言葉だけです。`)}</p>
      <button type="button" className="secondary" data-ext-id="public-search" disabled={search.searching} onClick={() => void search.search(words, kinds)}><Globe size={14} aria-hidden="true" />{search.searching && current ? t("Searching…", "検索中…") : t(`Search for “${words}”`, `「${words}」を探す`)}</button>
    </div>}
    {current && search.failures.filter((item) => kinds.includes(item.kind)).map((item) => <div className="pv-actions" role="alert" key={item.kind}>
      <p className="pv-result">{titles[item.kind]}: {item.busy ? t("the limit of searches is reached. Try again in a minute.", "検索回数の上限に達しました。1分ほど待ってから、もう一度試してください。") : item.text}</p>
      <button type="button" className="secondary" disabled={search.searching} onClick={() => void search.search(words, kinds)}>{t("Try again", "もう一度")}</button>
    </div>)}
    {current && kinds.filter((kind) => search.found[kind]).map((kind) => {
      const list = rows(kind);
      const short = kinds.length > 1 && !search.whole.includes(kind);
      return <div className="ext-group" key={kind} role="group" aria-label={titles[kind]}>
        <div className="ext-group-head"><h5>{titles[kind]}</h5></div>
        {list.length ? <ul className="ext-items">{short ? list.slice(0, FEW) : list}</ul> : <p className="pv-note">{t("Nothing matches.", "一致するものはありません。")}</p>}
        {short && list.length > FEW && <button type="button" className="text-button ext-all" onClick={() => search.showWhole(kind)}>{t(`Show all ${list.length}`, `${list.length}件をすべて表示`)}</button>}
      </div>;
    })}
    {done && <p className="pv-note">{t("Anyone can publish there, and CreateCode does not check it. Look at who made it before you add it.", "だれでも公開でき、CreateCode では審査していません。追加する前に提供元を確認してください。")}</p>}
  </section>;
}

/** What to enter before a server is added. What the form shows is exactly what is added. */
function ServerForm({ server, name: proposed, servers, connections }: { server: RegistryServer; name: string; servers: MCPServer[]; connections: Connections }) {
  const { t } = useI18n();
  const [name, setName] = useState(() => serverName(proposed, servers.map((item) => item.name)));
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(server.values.map((item) => [item.name, item.default ?? ""])));
  const [line, setLine] = useState(() => server.command ? joinCommand([server.command, ...(server.args ?? [])]) : "");
  const [error, setError] = useState("");
  // A README shows an example, so its command can be changed; the registry gives the maker's own.
  const example = server.source === "README";
  const parts = splitCommand(line);
  const left = (server.replace ?? []).filter((item) => parts.includes(item));
  const ready = !!name.trim() && (!!server.url || parts.length > 0) && server.values.every((item) => !item.required || values[item.name]?.trim());
  const needs = parts[0] === "docker" ? "Docker" : parts[0] === "uvx" ? "uv" : parts[0] === "npx" ? "Node.js" : parts[0] ?? "";

  return <form className="pv-form ext-form" aria-label={t(`Add ${server.name}`, `${server.name} を追加`)} onSubmit={(event) => {
    event.preventDefault();
    if (connections.busy || !ready) return;
    setError("");
    const filled = Object.fromEntries(server.values.filter((item) => values[item.name]?.trim()).map((item) => [item.name, server.url && item.name.toLowerCase() === "authorization" ? authorizationValue(values[item.name]) : values[item.name].trim()]));
    const next: NewServer = server.url ? { name: name.trim(), url: server.url, headers: filled } : { name: name.trim(), command: parts[0], args: parts.slice(1), env: filled };
    void connections.add(next).then((problem) => { if (problem) setError(problem); });
  }}>
    {example && !server.url
      ? <label className="pv-field">{t("Runs this command", "実行するコマンド")}
        <input className="ext-command" autoComplete="off" spellCheck={false} value={line} disabled={connections.busy} onChange={(event) => setLine(event.target.value)} />
        {left.length > 0 && <small className="ext-hint" role="status">{t(`Replace with your own: ${left.join(", ")}`, `自分の値に書き換えてください：${left.join("、")}`)}</small>}
      </label>
      : <div className="ext-target"><span>{server.url ? t("Connects to", "接続先") : t("Runs this command", "実行するコマンド")}</span><code className="mcp-consent-command">{server.url || line}</code></div>}
    <label className="pv-field">{t("Name", "名前")}
      <input maxLength={64} autoComplete="off" value={name} disabled={connections.busy} onChange={(event) => setName(event.target.value)} />
    </label>
    {server.values.map((item) => <label className="pv-field" key={item.name}>{item.required || example ? item.name : t(`${item.name} (optional)`, `${item.name}（任意）`)}
      <input type={item.secret ? "password" : "text"} autoComplete={item.secret ? "new-password" : "off"} spellCheck={false} value={values[item.name] ?? ""} disabled={connections.busy} onChange={(event) => setValues((all) => ({ ...all, [item.name]: event.target.value }))} />
      {item.description && <small className="ext-hint">{example ? t(`In the README: ${item.description}`, `README での例：${item.description}`) : item.description}</small>}
    </label>)}
    {example && server.values.length > 0 && <p className="pv-note">{t("Read from the README, which does not say which of these are needed. The repository explains them.", "README から読み取りました。どれが必須かは書かれていないため、リポジトリの説明を確認してください。")}</p>}
    <p className="pv-note">{server.url
      ? t("The agent's requests, and the values you enter, are sent to this address. If it asks for a sign-in, you do that next.", "エージェントの依頼と、入力した値を、この接続先へ送ります。サインインが必要な場合は、追加したあとに行います。")
      : t(`This program is downloaded and runs on the CreateCode server with your user permissions. It needs ${needs}. Add only what you trust.`, `このプログラムを取得し、CreateCode のサーバー上であなたのユーザー権限で動かします。${needs} が必要です。信頼できるものだけを追加してください。`)}</p>
    {error && <p className="pv-result" role="alert">{error}</p>}
    <div className="pv-actions"><button type="submit" className="primary" disabled={connections.busy || !ready}>{connections.busy ? t("Adding…", "追加中…") : server.url ? t("Add", "追加") : t("Add and allow to run", "実行を許可して追加")}</button></div>
  </form>;
}

export function RegistryServerPage({ server, servers, canManage, connections, onBack }: {
  server: RegistryServer; servers: MCPServer[]; canManage: boolean; connections: Connections; onBack: () => void;
}) {
  const { t, language } = useI18n();
  const usable = !!server.url || !!server.command;
  return <ExtensionPage title={server.name} kind="connection" meta={t(`Connection · By ${server.publisher}`, `接続・提供元：${server.publisher}`) + (server.stars === undefined ? "" : t(` · ${server.stars.toLocaleString(language)} stars`, `・スター${server.stars.toLocaleString(language)}`))} onBack={onBack}>
    {server.description && <p className="ext-lead">{server.description}</p>}
    {!usable && <p className="pv-note">{t("Its entry does not say enough to connect from here. Its website may explain how; then use “Add your own”.", "登録されている情報だけでは、ここから接続できません。公式サイトに手順があれば、「自分で追加」から追加できます。")}</p>}
    {usable && canManage && <ServerForm server={server} name={server.name} servers={servers} connections={connections} />}
    <dl className="ext-facts">
      <dt>{t("Registered as", "登録名")}</dt><dd>{server.id}</dd>
      {server.version && <><dt>{t("Version", "バージョン")}</dt><dd>{server.version}</dd></>}
    </dl>
    {server.homepage && <div className="pv-actions"><button type="button" className="secondary" onClick={() => openExternalURL(server.homepage!)}>{/^https:\/\/github\.com\//.test(server.homepage) ? t("Open on GitHub", "GitHub で開く") : t("Open its website", "公式サイトを開く")}</button></div>}
  </ExtensionPage>;
}

/** A repository with an MCP server: the ways to connect that it states itself. */
export function ServerRepoPage({ repo, servers, canManage, connections, onBack, onAddOwn }: {
  repo: GitHubRepo; servers: MCPServer[]; canManage: boolean; connections: Connections; onBack: () => void; onAddOwn: () => void;
}) {
  const { t, language } = useI18n();
  const [setups, setSetups] = useState<RegistryServer[]>();
  const [failure, setFailure] = useState<unknown>();
  const [attempt, setAttempt] = useState(0);
  const [chosen, setChosen] = useState(0);
  useEffect(() => {
    let stopped = false;
    setFailure(undefined);
    json<{ items: RegistryServer[] }>(`/mcp-github/${repo.repo.split("/").map(encodeURIComponent).join("/")}`)
      .then(({ items }) => { if (!stopped) setSetups(items); }, (reason: unknown) => { if (!stopped) setFailure(reason); });
    return () => { stopped = true; };
  }, [repo.repo, attempt]);
  const setup = setups?.[chosen];
  const label = (item: RegistryServer) => item.url || joinCommand([item.command ?? "", ...(item.args ?? [])]);

  return <ExtensionPage title={repo.repo.split("/")[1]} kind="connection" meta={repoMeta(repo, t, language)} onBack={onBack}
    action={<button type="button" className="secondary" onClick={() => openExternalURL(`https://github.com/${repo.repo}`)}>{t("Open on GitHub", "GitHub で開く")}</button>}>
    {repo.description && <p className="ext-lead">{repo.description}</p>}
    {failure ? <div className="pv-actions" role="alert"><p className="pv-result">{failure instanceof APIError && failure.status === 429 ? t("GitHub accepts no more requests right now. Try again later.", "GitHub への問い合わせが上限に達しました。しばらくしてから、もう一度試してください。") : errorText(failure)}</p><button type="button" className="secondary" onClick={() => setAttempt((value) => value + 1)}>{t("Try again", "もう一度")}</button></div>
      : !setups ? <p className="pv-note" role="status">{t("Reading how to connect…", "接続方法を確認中…")}</p>
        : !setup ? <>
          <p className="pv-note">{t("No setup was found that can be filled in here. It may need an installation first, or may not be an MCP server. If the repository explains how to connect, add it yourself.", "ここで自動入力できる設定は見つかりませんでした。先にインストールが必要か、MCP サーバーではない可能性があります。リポジトリに接続方法があれば、自分で追加できます。")}</p>
          {canManage && <div className="pv-actions"><button type="button" className="secondary" onClick={onAddOwn}>{t("Add your own", "自分で追加")}</button></div>}
        </>
          : <>
            {setups.length > 1 && <label className="pv-field">{t("Way to connect", "接続方法")}
              <select value={chosen} disabled={connections.busy} onChange={(event) => setChosen(Number(event.target.value))}>{setups.map((item, at) => <option key={item.id} value={at}>{label(item)}</option>)}</select>
            </label>}
            {canManage && <ServerForm key={setup.id} server={setup} name={setup.name} servers={servers} connections={connections} />}
          </>}
  </ExtensionPage>;
}

const MANY = 24;

/** What a repository holds, read before anything of it is saved. */
export function RepoPage({ repo, installed, canManage, plugins, onBack, onOpenInstalled }: {
  repo: GitHubRepo; installed: string[]; canManage: boolean; plugins: Plugins; onBack: () => void; onOpenInstalled: (name: string) => void;
}) {
  const { t, language } = useI18n();
  const id = repo.repo.toLowerCase().replace("/", "~");
  const saved = plugins.sources.find((source) => source.id === id);
  const [read, setRead] = useState<PluginSource>();
  const [failure, setFailure] = useState<unknown>();
  const [attempt, setAttempt] = useState(0);
  const [filter, setFilter] = useState("");
  const [limit, setLimit] = useState(MANY);
  const here = !!saved;
  useEffect(() => {
    if (here) return;
    let stopped = false;
    setFailure(undefined);
    json<PluginSource>(`/plugins/github/${repo.repo.split("/").map(encodeURIComponent).join("/")}`)
      .then((source) => { if (!stopped) setRead(source); }, (reason: unknown) => { if (!stopped) setFailure(reason); });
    return () => { stopped = true; };
  }, [repo.repo, here, attempt]);
  const status = failure instanceof APIError ? failure.status : 0;
  const error = !failure || here ? "" : status === 404 ? t("No plugin or skill was found in it.", "プラグインもスキルも見つかりませんでした。")
    : status === 429 ? t("GitHub accepts no more requests right now. Try again later.", "GitHub への問い合わせが上限に達しました。しばらくしてから、もう一度試してください。") : errorText(failure);
  const source = saved ?? read;
  const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
  const entries = (source?.plugins ?? []).filter((item) => words.every((word) => `${item.name} ${item.description}`.toLowerCase().includes(word)));
  const groups: [string, SourcePlugin[]][] = [
    [t("Plugins", "プラグイン"), entries.filter((item) => item.kind !== "skill")],
    [t("Skills", "スキル"), entries.filter((item) => item.kind === "skill")],
  ];

  return <ExtensionPage title={repo.repo.split("/")[1]} meta={repoMeta(repo, t, language)} onBack={onBack}
    action={<button type="button" className="secondary" onClick={() => openExternalURL(`https://github.com/${repo.repo}`)}>{t("Open on GitHub", "GitHub で開く")}</button>}>
    {repo.description && <p className="ext-lead">{repo.description}</p>}
    {error ? <div className="pv-actions" role="alert"><p className="pv-result">{error}</p><button type="button" className="secondary" onClick={() => setAttempt((value) => value + 1)}>{t("Try again", "もう一度")}</button></div>
      : !source ? <p className="pv-note" role="status">{t("Looking inside…", "中身を確認中…")}</p>
        : <>
          <p className="pv-note">{t("Adding only downloads the files. Nothing runs until you have looked inside and turned it on.", "追加ではファイルを取り込むだけです。中身を見てオンにするまで、何も動きません。")}</p>
          {source.plugins.length > MANY && <label className="pv-field">{t("Filter", "絞り込む")}<input type="search" value={filter} onChange={(event) => { setFilter(event.target.value); setLimit(MANY); }} /></label>}
          {groups.map(([title, items]) => items.length > 0 && <section key={title} role="group" aria-label={title}>
            <h5>{title}</h5>
            <ul className="ext-sources">{items.slice(0, limit).map((item, at) => <li key={`${at}-${item.name}`}>
              <span className="pv-name">{item.name || t("Unnamed", "名前なし")}<small>{item.installable ? item.description : t("Cannot be added here", "ここでは追加できません")}</small></span>
              {item.installed && installed.includes(item.name)
                ? <button type="button" className="secondary" aria-label={t(`Open ${item.name}`, `${item.name} を開く`)} onClick={() => onOpenInstalled(item.name)}>{t("Added", "追加済み")}</button>
                : canManage && item.installable && <AddButton name={item.name} busy={plugins.working === `${source.id}/${item.name}`} disabled={!!plugins.working} onAdd={() => void plugins.install(source, item)} />}
            </li>)}</ul>
            {items.length > limit && <button type="button" className="text-button ext-all" onClick={() => setLimit((value) => value + MANY)}>{t(`Show more (${items.length - limit} left)`, `もっと表示（残り${items.length - limit}件）`)}</button>}
          </section>)}
          {!entries.length && <p className="pv-note" role="status">{t("Nothing matches.", "一致するものはありません。")}</p>}
        </>}
  </ExtensionPage>;
}
