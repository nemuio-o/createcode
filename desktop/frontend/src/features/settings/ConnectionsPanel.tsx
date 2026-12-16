import { useCallback, useEffect, useRef, useState } from "react";
import { Plus } from "lucide-react";
import { APIError, json } from "../../api";
import { useI18n } from "../../i18n";
import { AddServerForm } from "./AddServerForm";
import { ExtensionRow, Initial, Switch, Warnings } from "./ExtensionParts";
import { MCPSignIn } from "./MCPSignIn";
import { MCPTrustConsentDialog, fullCommandLine } from "./MCPTrustConsentDialog";
import { RECOMMENDED_SERVERS, errorText, matches, sourceLabel } from "./extensionsModel";
import type { MCPCheck, MCPServer, NewServer, RecommendedServer } from "./extensionsModel";

type Checks = Record<string, MCPCheck | "checking" | undefined>;

/** MCP servers: what is connected, known services to add with one press, and a form for any other. */
export function ConnectionsPanel({ servers, warnings, query, canManage, reload }: {
  servers: MCPServer[];
  warnings: string[];
  query: string;
  canManage: boolean;
  reload: () => Promise<void>;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState("");
  const [adding, setAdding] = useState<RecommendedServer | "own" | undefined>();
  const [consent, setConsent] = useState<{ server: MCPServer } | { known: RecommendedServer } | undefined>();
  const [signInNow, setSignInNow] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [checks, setChecks] = useState<Checks>({});
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);

  const check = useCallback(async (name: string) => {
    setChecks((all) => ({ ...all, [name]: "checking" }));
    let result: MCPCheck;
    try {
      const raw = await json<MCPCheck>("/mcp/check", "POST", { name });
      result = { ...raw, tools: raw.tools ?? [] };
    } catch (reason) {
      result = { ok: false, needsSignIn: false, message: errorText(reason), tools: [] };
    }
    if (alive.current) setChecks((all) => ({ ...all, [name]: result }));
  }, []);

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

  const add = (server: NewServer, known?: RecommendedServer) => run(async () => {
    await json("/mcp", "POST", server);
    await reload();
    setAdding(undefined);
    setOpen(server.name);
    if (known?.kind === "signin") setSignInNow(server.name);
    else void check(server.name);
  });

  const update = (server: MCPServer, change: Record<string, unknown>) => json("/mcp", "PUT", { name: server.name, source: server.source, ...change });

  const turnOn = (server: MCPServer) => run(async () => {
    if (!server.trusted) await update(server, { trusted: true, digest: server.digest });
    if (!server.enabled) await update(server, { enabled: true });
    await reload();
    setOpen(server.name);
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
    await json(`/mcp/${encodeURIComponent(server.name)}?source=${encodeURIComponent(server.source)}`, "DELETE");
    setOpen("");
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
    if (known.kind === "key") setAdding(known);
    else setConsent({ known });
  };

  const state = (server: MCPServer): { text: string; tone?: "warn" | "error" } => {
    if (!server.enabled) return { text: t("Off", "オフ") };
    if (!server.trusted) return { text: t("Waiting for your approval", "許可待ち"), tone: "warn" };
    const result = checks[server.name];
    if (result === "checking") return { text: t("Checking…", "確認中…") };
    if (server.auth?.expired) return { text: t("Sign-in expired", "サインインの期限切れ"), tone: "warn" };
    if (result?.ok) {
      const count = result.tools.filter((tool) => tool.enabled).length;
      return { text: t(`${count} tools`, `ツール${count}個`) };
    }
    if (result?.needsSignIn) return { text: t("Sign-in needed", "サインインが必要"), tone: "warn" };
    if (result) return { text: t("Could not connect", "つながりません"), tone: "error" };
    return { text: t("On", "オン") };
  };

  const shown = servers.filter((server) => matches(query, server.name, server.url, server.command));
  const taken = new Set(servers.map((server) => server.name.toLowerCase()));
  const urls = new Set(servers.map((server) => server.url?.replace(/\/$/, "")).filter(Boolean));
  const known = RECOMMENDED_SERVERS.filter((item) => !taken.has(item.name.toLowerCase()) && !urls.has(item.url?.replace(/\/$/, "")) && matches(query, item.name, ...item.description));
  const subject = consent && ("server" in consent ? consent.server
    : { name: consent.known.name, source: "createcode-user", transport: consent.known.url ? "http" : "stdio", url: consent.known.url, command: consent.known.command, args: consent.known.args, envKeys: [], headerKeys: [] });

  return <div className="ext-panel">
    {subject && <MCPTrustConsentDialog server={subject} busy={busy} onCancel={() => setConsent(undefined)} onConfirm={() => {
      const target = consent!;
      void ("server" in target ? turnOn(target.server) : add({ name: target.known.name, url: target.known.url, command: target.known.command, args: target.known.args }, target.known).then(setError)).finally(() => setConsent(undefined));
    }} />}
    {error && <p className="pv-result" role="alert">{error}</p>}
    {adding && <AddServerForm key={adding === "own" ? "own" : adding.name} preset={adding === "own" ? undefined : adding} busy={busy} onAdd={(server) => add(server)} onCancel={() => setAdding(undefined)} />}

    {(shown.length > 0 || !query) && <section aria-labelledby="ext-connected">
      <div className="pv-section-head">
        <h4 id="ext-connected">{t("Added", "追加済み")}</h4>
        {canManage && adding !== "own" && <button type="button" className="secondary" onClick={() => setAdding("own")}><Plus size={14} aria-hidden="true" />{t("Add your own", "自分で追加")}</button>}
      </div>
      {shown.length ? <ul className="pv-list">
        {shown.map((server) => {
          const current = state(server);
          const result = checks[server.name];
          const on = server.enabled && server.trusted;
          return <ExtensionRow key={server.name} id={`ext-server-${servers.indexOf(server)}`} name={server.name} detail={current.text} tone={current.tone} open={open === server.name}
            onOpen={() => {
              const opening = open !== server.name;
              setOpen(opening ? server.name : "");
              if (opening && on && canManage && !result && server.url) void check(server.name);
            }}
            action={<Switch label={t(`Use ${server.name}`, `${server.name} を使う`)} checked={on} disabled={busy || !canManage} onChange={(next) => toggle(server, next)} />}>
            <dl className="ext-facts">
              <dt>{server.url ? t("Address", "接続先") : t("Command", "コマンド")}</dt><dd>{server.url || fullCommandLine(server)}</dd>
              <dt>{t("Set in", "設定元")}</dt><dd>{sourceLabel(server.source, t)}</dd>
              {[...server.envKeys, ...server.headerKeys].length > 0 && <><dt>{t("Saved values", "保存した値")}</dt><dd>{[...server.envKeys, ...server.headerKeys].join(", ")}</dd></>}
            </dl>
            {on && result && result !== "checking" && !result.ok && !result.needsSignIn && <p className="pv-result" role="alert">{result.message || t("The server did not answer.", "サーバーから応答がありません。")}</p>}
            {on && server.url && (signInNow === server.name || server.auth?.signedIn || server.auth?.expired || server.auth?.flow || (result && result !== "checking" && result.needsSignIn)) &&
              <MCPSignIn server={server} canManage={canManage} autoStart={signInNow === server.name} onChanged={() => { setSignInNow(""); void reload().then(() => check(server.name)); }} />}
            {on && result && result !== "checking" && result.ok && <ToolList server={server} check={result} disabled={busy || !canManage || !server.native} onToggle={(tool, next) => toggleTool(server, tool, next)} />}
            {canManage && <ServerActions server={server} busy={busy || result === "checking"} onCheck={on ? () => void check(server.name) : undefined} onRemove={() => void remove(server)} />}
          </ExtensionRow>;
        })}
      </ul> : <p className="ext-empty">{t("Nothing connected yet. Choose a service below, or add your own.", "まだ何もつないでいません。下から選ぶか、自分で追加してください。")}</p>}
      <Warnings items={warnings} label={t("Notices about server settings", "サーバー設定についての注意")} />
    </section>}

    {canManage && known.length > 0 && <section aria-labelledby="ext-known">
      <h4 id="ext-known">{t("Recommended", "おすすめ")}</h4>
      <ul className="ext-cards">
        {known.map((item) => <li key={item.name}>
          <Initial name={item.name} />
          <span className="pv-name">{item.name}<small>{t(...item.description)}</small></span>
          <button type="button" className="secondary" aria-label={t(`Add ${item.name}`, `${item.name} を追加`)} disabled={busy} onClick={() => choose(item)}>{t("Add", "追加")}</button>
        </li>)}
      </ul>
    </section>}
    {query && !shown.length && !known.length && <p className="ext-empty" role="status">{t("Nothing matches.", "一致するものはありません。")}</p>}
  </div>;
}

function ToolList({ server, check, disabled, onToggle }: { server: MCPServer; check: MCPCheck; disabled: boolean; onToggle: (tool: string, on: boolean) => Promise<void> }) {
  const { t } = useI18n();
  if (!check.tools.length) return <p className="pv-note" role="status">{t("Connected. This server offers no tools.", "つながりました。このサーバーにツールはありません。")}</p>;
  return <div className="ext-tools">
    <h5 id={`ext-tools-${server.name}`}>{t("Tools the agent can use", "エージェントが使えるツール")}</h5>
    <ul aria-labelledby={`ext-tools-${server.name}`}>
      {check.tools.map((tool) => <li key={tool.name}>
        <span className="pv-name">{tool.name}{tool.description && <small>{tool.description}</small>}</span>
        <Switch label={t(`Use ${tool.name}`, `${tool.name} を使う`)} checked={tool.enabled} disabled={disabled} onChange={(on) => onToggle(tool.name, on)} />
      </li>)}
    </ul>
  </div>;
}

function ServerActions({ server, busy, onCheck, onRemove }: { server: MCPServer; busy: boolean; onCheck?: () => void; onRemove: () => void }) {
  const { t } = useI18n();
  const [asking, setAsking] = useState(false);
  if (asking) return <div className="pv-confirm" role="group" aria-label={t(`Remove ${server.name}`, `${server.name} を削除`)}>
    <p>{t("Its settings, saved values, and sign-in are deleted from this server.", "設定、保存した値、サインインをこのサーバーから削除します。")}</p>
    <div className="pv-actions">
      <button type="button" className="danger" disabled={busy} onClick={onRemove}>{t("Remove", "削除する")}</button>
      <button ref={(node) => node?.focus()} type="button" className="secondary" disabled={busy} onClick={() => setAsking(false)}>{t("Cancel", "キャンセル")}</button>
    </div>
  </div>;
  return <div className="pv-actions">
    {onCheck && <button type="button" className="secondary" disabled={busy} onClick={onCheck}>{t("Check connection", "接続を確認")}</button>}
    {server.native
      ? <button type="button" className="text-button pv-remove" disabled={busy} onClick={() => setAsking(true)}>{t("Remove…", "削除…")}</button>
      : <p className="pv-note">{t("Set in another file. Remove it there; here you can turn it off.", "別のファイルで設定されています。削除はそのファイルで行います。ここではオフにできます。")}</p>}
  </div>;
}
