import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { APIError, json } from "../../api";
import { useI18n } from "../../i18n";
import { AddServerForm } from "./AddServerForm";
import { ConfirmRemove, Examples, ExtensionPage, Fold, Switch } from "./ExtensionParts";
import type { Tone } from "./ExtensionParts";
import { MCPSignIn, signInApi } from "./MCPSignIn";
import { MCPTrustConsentDialog, fullCommandLine } from "./MCPTrustConsentDialog";
import { RECOMMENDED_SERVERS, errorText, inFolder, knownService, sourceLabel } from "./extensionsModel";
import type { ExtensionView, MCPCheck, MCPServer, NewServer, RecommendedServer } from "./extensionsModel";

type Checks = Record<string, MCPCheck | "checking" | undefined>;
export type Connections = ReturnType<typeof useConnections>;

/** MCP servers: their state, and every change to them. */
export function useConnections({ cwd, servers, reload, show }: {
  cwd: string;
  servers: MCPServer[];
  reload: () => Promise<void>;
  show: (view?: ExtensionView) => void;
}) {
  const { t } = useI18n();
  const [consent, setConsent] = useState<{ server: MCPServer } | { known: RecommendedServer } | undefined>();
  const [signInNow, setSignInNow] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [checks, setChecks] = useState<Checks>({});
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  useEffect(() => { setChecks({}); }, [cwd]);

  const check = useCallback(async (name: string) => {
    setChecks((all) => ({ ...all, [name]: "checking" }));
    let result: MCPCheck;
    try {
      const raw = await json<MCPCheck>(inFolder("/mcp/check", cwd), "POST", { name });
      result = { ...raw, tools: raw.tools ?? [] };
    } catch (reason) {
      result = { ok: false, needsSignIn: false, message: errorText(reason), tools: [] };
    }
    if (alive.current) setChecks((all) => ({ ...all, [name]: result }));
  }, [cwd]);

  const run = async (work: () => Promise<void>): Promise<string> => {
    setBusy(true);
    setError("");
    try {
      await work();
      return "";
    } catch (reason) {
      if (reason instanceof APIError && reason.status === 409) await reload();
      return errorText(reason);
    } finally {
      if (alive.current) setBusy(false);
    }
  };
  const update = (server: MCPServer, change: Record<string, unknown>) => json(inFolder("/mcp", cwd), "PUT", { name: server.name, source: server.source, ...change });

  const add = (server: NewServer, known?: RecommendedServer) => run(async () => {
    await json(inFolder("/mcp", cwd), "POST", server);
    await reload();
    show({ page: "server", name: server.name });
    if (known?.kind === "signin") setSignInNow(server.name);
    else void check(server.name);
  });

  const turnOn = (server: MCPServer) => run(async () => {
    if (!server.trusted) await update(server, { trusted: true, digest: server.digest });
    if (!server.enabled) await update(server, { enabled: true });
    await reload();
    void check(server.name);
  }).then(setError);

  const toggle = (server: MCPServer, on: boolean) => {
    if (on && !server.trusted) setConsent({ server });
    else if (on) return turnOn(server);
    else return run(async () => {
      await update(server, { enabled: false });
      setChecks((all) => ({ ...all, [server.name]: undefined }));
      await reload();
    }).then(setError);
  };

  const remove = (server: MCPServer) => run(async () => {
    await json(inFolder(`/mcp/${encodeURIComponent(server.name)}?source=${encodeURIComponent(server.source)}`, cwd), "DELETE");
    show();
    setChecks((all) => ({ ...all, [server.name]: undefined }));
    await reload();
  }).then(setError);

  const toggleTool = (server: MCPServer, tool: string, on: boolean) => {
    const off = new Set(server.disabledTools ?? []);
    if (on) off.delete(tool); else off.add(tool);
    return run(async () => {
      await update(server, { disabledTools: [...off] });
      setChecks((all) => {
        const current = all[server.name];
        return !current || current === "checking" ? all : { ...all, [server.name]: { ...current, tools: current.tools.map((item) => item.name === tool ? { ...item, enabled: on } : item) } };
      });
      await reload();
    }).then(setError);
  };

  const choose = (known: RecommendedServer) => {
    setError("");
    if (known.kind === "key") show({ page: "add", known: known.name });
    else setConsent({ known });
  };

  const state = (server: MCPServer): { text: string; tone?: Tone } => {
    if (!server.enabled) return { text: t("Off", "オフ") };
    if (!server.trusted) return { text: t("Waiting for your approval", "許可待ち"), tone: "warn" };
    const result = checks[server.name];
    if (result === "checking") return { text: t("Checking…", "確認中…") };
    if (server.auth?.expired) return { text: t("Sign-in expired", "サインインの期限切れ"), tone: "warn" };
    if (result?.ok) {
      const count = result.tools.filter((tool) => tool.enabled).length;
      return { text: t(`${count} tool${count === 1 ? "" : "s"}`, `ツール${count}個`) };
    }
    if (result?.needsSignIn) return { text: t("Sign-in needed", "サインインが必要"), tone: "warn" };
    if (result) return { text: t("Could not connect", "つながりません"), tone: "error" };
    return { text: t("On", "オン") };
  };

  const subject = consent && ("server" in consent ? consent.server
    : { name: consent.known.name, source: "createcode-user", transport: consent.known.url ? "http" : "stdio", url: consent.known.url, command: consent.known.command, args: consent.known.args, envKeys: [], headerKeys: [] });
  const dialog = subject && <MCPTrustConsentDialog server={subject} busy={busy} onCancel={() => setConsent(undefined)} onConfirm={() => {
    const target = consent!;
    void ("server" in target ? turnOn(target.server) : add({ name: target.known.name, url: target.known.url, command: target.known.command, args: target.known.args }, target.known).then(setError)).finally(() => setConsent(undefined));
  }} />;

  const taken = new Set(servers.map((server) => server.name.toLowerCase()));
  const used = new Set(servers.map(knownService));
  return {
    busy, error, checks, dialog, state, check, add, toggle, remove, toggleTool, choose, signInNow,
    clearError: () => setError(""),
    signedIn: (name: string) => { setSignInNow(""); void reload().then(() => check(name)); },
    /** Known services that are not set up yet. */
    offers: RECOMMENDED_SERVERS.filter((item) => !taken.has(item.name.toLowerCase()) && !used.has(item)),
  };
}

export function ServerPage({ server, ask, cwd, canManage, connections, onBack, onTry }: {
  server: MCPServer; ask: boolean; cwd: string; canManage: boolean; connections: Connections; onBack: () => void; onTry?: (text: string) => void;
}) {
  const { t } = useI18n();
  const { busy, checks, state, check, signInNow } = connections;
  const [asking, setAsking] = useState(ask);
  const api = useMemo(() => signInApi(cwd), [cwd]);
  const known = knownService(server);
  const current = state(server);
  const result = checks[server.name];
  const done = result && result !== "checking" ? result : undefined;
  const on = server.enabled && server.trusted;
  const saved = [...server.envKeys, ...server.headerKeys];
  const asks = useRef(false);
  useEffect(() => {
    // A server that runs a command is started only when asked.
    if (asks.current || !on || !canManage || result || !server.url || signInNow === server.name) return;
    asks.current = true;
    void check(server.name);
  }, [on, canManage, result, server.url, server.name, signInNow, check]);

  return <ExtensionPage title={server.name} kind="connection" logo={known?.logo} meta={current.text} tone={current.tone} onBack={onBack}
    action={<Switch label={t(`Use ${server.name}`, `${server.name} を使う`)} checked={on} disabled={busy || !canManage} onChange={(next) => connections.toggle(server, next)} />}>
    {known && <p className="ext-lead">{t(...known.description)}</p>}
    {on && done && !done.ok && !done.needsSignIn && <p className="pv-result" role="alert">{done.message || t("The server did not answer.", "サーバーから応答がありません。")}</p>}
    {on && server.url && (signInNow === server.name || server.auth?.signedIn || server.auth?.expired || server.auth?.flow || done?.needsSignIn) &&
      <MCPSignIn server={server} canManage={canManage} autoStart={signInNow === server.name} api={api} onChanged={() => connections.signedIn(server.name)} />}
    {on && known && <Examples items={known.examples.map((item) => t(...item))} onTry={onTry} />}
    {on && done?.ok && <ToolList server={server} check={done} disabled={busy || !canManage || !server.native} onToggle={(tool, next) => connections.toggleTool(server, tool, next)} />}
    <Fold title={t("Connection details", "接続の詳細")}>
      <dl className="ext-facts">
        <dt>{server.url ? t("Address", "接続先") : t("Command", "コマンド")}</dt><dd>{server.url || fullCommandLine(server)}</dd>
        <dt>{t("Set in", "設定元")}</dt><dd>{sourceLabel(server.source, t)}</dd>
        {saved.length > 0 && <><dt>{t("Saved values", "保存した値")}</dt><dd>{saved.join(", ")}</dd></>}
      </dl>
    </Fold>
    {canManage && (asking
      ? <ConfirmRemove name={server.name} text={t("Its settings, saved values, and sign-in are deleted from this server.", "設定、保存した値、サインインをこのサーバーから削除します。")} busy={busy} onRemove={() => void connections.remove(server)} onCancel={() => setAsking(false)} />
      : <div className="pv-actions">
        {on && <button type="button" className="secondary" disabled={busy || result === "checking"} onClick={() => void check(server.name)}>{t("Check connection", "接続を確認")}</button>}
        {server.native
          ? <button type="button" className="text-button pv-remove" disabled={busy} onClick={() => setAsking(true)}>{t("Remove…", "削除…")}</button>
          : <p className="pv-note">{t("Set in another file. Remove it there; here you can turn it off.", "別のファイルで設定されています。削除はそのファイルで行います。ここではオフにできます。")}</p>}
      </div>)}
  </ExtensionPage>;
}

/** A known service before it is added: what it is for, and what adding it does. */
export function OfferPage({ offer, canManage, connections, onBack }: { offer: RecommendedServer; canManage: boolean; connections: Connections; onBack: () => void }) {
  const { t } = useI18n();
  const next = {
    open: t("No account is needed.", "アカウントは要りません。"),
    signin: t(`After you add it, sign in to ${offer.name} in the browser.`, `追加したあと、ブラウザで ${offer.name} にサインインします。`),
    key: t(`You need an access token from ${offer.name}.`, `${offer.name} のアクセストークンが必要です。`),
    local: t("It runs on the computer of the CreateCode server and needs Node.js.", "CreateCode のサーバーがあるコンピューターで動きます。Node.js が必要です。"),
  }[offer.kind];
  return <ExtensionPage title={offer.name} kind="connection" logo={offer.logo} meta={t(`Connection · By ${offer.maker}`, `接続・提供元：${offer.maker}`)} onBack={onBack}
    action={canManage && <button type="button" className="primary" aria-label={t(`Add ${offer.name}`, `${offer.name} を追加`)} disabled={connections.busy} onClick={() => connections.choose(offer)}>{t("Add", "追加")}</button>}>
    <p className="ext-lead">{t(...offer.description)}</p>
    <p className="pv-note">{next}</p>
    <Examples items={offer.examples.map((item) => t(...item))} />
    <Fold title={t("Connection details", "接続の詳細")}>
      <dl className="ext-facts"><dt>{offer.url ? t("Address", "接続先") : t("Command", "コマンド")}</dt><dd>{offer.url || [offer.command, ...(offer.args ?? [])].join(" ")}</dd></dl>
    </Fold>
  </ExtensionPage>;
}

export function AddServerPage({ known, connections, onBack }: { known?: RecommendedServer; connections: Connections; onBack: () => void }) {
  const { t } = useI18n();
  return <ExtensionPage title={known ? t(`Add ${known.name}`, `${known.name} を追加`) : t("Add your own connection", "接続を自分で追加")} kind={known && "connection"} logo={known?.logo} onBack={onBack}>
    <AddServerForm preset={known} busy={connections.busy} onAdd={(server) => connections.add(server)} onCancel={onBack} />
  </ExtensionPage>;
}

function ToolList({ server, check, disabled, onToggle }: { server: MCPServer; check: MCPCheck; disabled: boolean; onToggle: (tool: string, on: boolean) => Promise<void> }) {
  const { t } = useI18n();
  if (!check.tools.length) return <p className="pv-note" role="status">{t("Connected. This server offers no tools.", "つながりました。このサーバーにツールはありません。")}</p>;
  return <section aria-labelledby={`ext-tools-${server.name}`}>
    <h5 id={`ext-tools-${server.name}`}>{t("Tools the agent can use", "エージェントが使えるツール")}</h5>
    <ul className="ext-tools" aria-labelledby={`ext-tools-${server.name}`}>
      {check.tools.map((tool) => <li key={tool.name}>
        <span className="pv-name">{tool.name}{tool.description && <small>{tool.description}</small>}</span>
        <Switch label={t(`Use ${tool.name}`, `${tool.name} を使う`)} checked={tool.enabled} disabled={disabled} onChange={(on) => onToggle(tool.name, on)} />
      </li>)}
    </ul>
  </section>;
}
