import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { behaviourChanges, parseSearchSetup, searchCheckView, searxngEnvironmentOverride, searxngUrlIssue } from "./behaviourModel";
import type { CustomSearchInput, SearchCheckView, SearchService, SearchSetup } from "./behaviourModel";
import { safeProviderHost } from "./modelSettings";
import { NEW_SEARCH_SERVICE, SearchServiceForm } from "./SearchServiceForm";
import { useBehaviourSettings } from "./useBehaviourSettings";

const POLL_MS = 2000;
/** The row that adds a service; "+" cannot be part of a service id. */
const NEW = "+new";
const errorText = (reason: unknown) => (reason instanceof Error ? reason.message : String(reason));
const serviceNames: Record<string, string> = { searxng: "SearXNG", exa: "Exa", tavily: "Tavily", brave: "Brave Search", serper: "Serper", deepseek: "DeepSeek" };

export function SearchSettings() {
  const { t } = useI18n();
  const settings = useBehaviourSettings("");
  const [setup, setSetup] = useState<SearchSetup>();
  const [setupError, setSetupError] = useState("");
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [check, setCheck] = useState<SearchCheckView | "checking">();
  const [open, setOpen] = useState("");
  const [serviceError, setServiceError] = useState<{ id: string; text: string }>();
  const opened = useRef(false);
  const mounted = useRef(true);
  const working = setup?.searxng.state === "working";

  async function load(method: "GET" | "POST" | "DELETE") {
    try {
      const next = parseSearchSetup(await json<unknown>("/search/setup", method));
      if (!mounted.current) return false;
      setSetup(next);
      // Nothing chosen yet: show what the standard service needs, without a press.
      if (!opened.current) { opened.current = true; if (!next.selected && !next.provider && !next.fixedBy) setOpen("searxng"); }
      setSetupError("");
      return true;
    } catch (reason) {
      if (mounted.current) setSetupError(errorText(reason));
      return false;
    }
  }

  useEffect(() => {
    mounted.current = true;
    void load("GET");
    return () => { mounted.current = false; };
  }, []);

  // Setup goes on without this page; follow it only while the page is open.
  useEffect(() => {
    if (!working) return;
    let timer: ReturnType<typeof setTimeout>;
    let stopped = false;
    const next = () => { timer = setTimeout(() => void load("GET").then(() => { if (!stopped) next(); }), POLL_MS); };
    next();
    return () => { stopped = true; clearTimeout(timer); };
  }, [working]);

  // The saved address changes on the server when setup ends.
  const wasWorking = useRef(false);
  useEffect(() => {
    if (wasWorking.current && !working) settings.reload();
    wasWorking.current = working;
  }, [working]);

  async function change(method: "GET" | "POST" | "DELETE") {
    if (busy) return;
    setBusy(true);
    setCheck(undefined);
    const done = await load(method);
    if (!mounted.current) return;
    if (done && method === "DELETE") { setRemoving(false); settings.reload(); }
    setBusy(false);
  }

  /** Chooses a service (with a key when one is given) or removes its key. Resolves to an error, or "". */
  async function changeService(id: string, method: "PUT" | "DELETE", apiKey?: string): Promise<string> {
    setBusy(true);
    setServiceError(undefined);
    try {
      const next = parseSearchSetup(await json<unknown>(`/search/services/${encodeURIComponent(id)}`, method, method === "PUT" ? (apiKey ? { apiKey } : {}) : undefined));
      if (mounted.current) setSetup(next);
      return "";
    } catch (reason) {
      return errorText(reason);
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  /** Adds a service, or changes or deletes one the user added. Resolves to an error, or "". */
  async function changeCustom(method: "POST" | "PUT" | "DELETE", id = "", input?: CustomSearchInput): Promise<string> {
    setBusy(true);
    setServiceError(undefined);
    try {
      const raw = await json<unknown>(`/search/custom${id ? `/${encodeURIComponent(id)}` : ""}`, method, input);
      const next = parseSearchSetup(raw);
      if (!mounted.current) return "";
      setSetup(next);
      const added = (raw as { id?: unknown }).id;
      if (method === "POST" && typeof added === "string") setOpen(added);
      if (method === "DELETE") setOpen("");
      return "";
    } catch (reason) {
      return errorText(reason);
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  async function use(id: string) {
    const problem = await changeService(id, "PUT");
    if (problem && mounted.current) setServiceError({ id, text: problem });
  }

  async function runCheck() {
    setCheck("checking");
    const result = await checkSearch({ url: "" });
    if (mounted.current) setCheck(result);
  }

  const savedURL = settings.snapshot?.value.searxngURL ?? "";
  const override = settings.snapshot ? searxngEnvironmentOverride(settings.snapshot.raw) : false;
  const box = setup?.searxng;
  const inUse = !setup ? "" : setup.fixedBy ? setup.provider : setup.selected;
  const searxngReady = override || !!savedURL;
  const stopped = !override && !!box?.managed && !box.running;
  const canChange = settings.canEdit && !setup?.fixedBy;
  const steps: Record<string, string> = {
    download: t("Downloading SearXNG… (1 of 3)", "SearXNG をダウンロード中…（1/3）"),
    start: t("Starting SearXNG… (2 of 3)", "SearXNG を起動中…（2/3）"),
    verify: t("Running a test search… (3 of 3)", "試しに検索中…（3/3）"),
  };
  const consent = (label: string) => <button type="button" className="primary" disabled={busy || !settings.canEdit} onClick={() => void change("POST")}>{label}</button>;

  const nameOf = (id: string) => serviceNames[id] ?? (setup?.services.find((service) => service.id === id)?.name || id);

  function row(id: string, detail: string, state: { text: string; tone?: "warn" | "error" }, ready: boolean, body: ReactNode) {
    const name = nameOf(id);
    const expanded = open === id;
    const bodyID = `search-service-${id}`;
    const action = ready
      ? <button type="button" className="secondary" disabled={busy || !canChange} aria-label={t(`Use ${name}`, `${name} を使う`)} onClick={() => void use(id)}>{t("Use", "使う")}</button>
      : !expanded && settings.canEdit && !(id === "searxng" && working) && <button type="button" className="secondary" aria-label={t(`Set up ${name}`, `${name} を設定`)} onClick={() => setOpen(id)}>{t("Set up", "設定")}</button>;
    return <li key={id} className="pv-row" data-service={id}>
      <div className="pv-head">
        <button type="button" className="pv-toggle" aria-expanded={expanded} aria-controls={expanded ? bodyID : undefined} onClick={() => { setRemoving(false); setOpen(expanded ? "" : id); }}>
          <ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />
          <span className="pv-text">
            <span className="pv-name">{name}<small>{detail}</small></span>
            {state.text && <span className="pv-state" data-tone={state.tone} role={id === "searxng" && working ? "status" : undefined}>{state.text}</span>}
          </span>
        </button>
        {id === inUse ? <span className="pv-in-use">{t("In use", "使用中")}</span> : action}
      </div>
      {serviceError?.id === id && <p className="pv-result search-row-error" role="alert">{serviceError.text}</p>}
      {expanded && <div className="pv-body" id={bodyID}>{body}</div>}
    </li>;
  }

  function searxngBody() {
    if (!setup || !box) return null;
    const own = <details className="pv-advanced settings-disclosure">
      <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t("Use a SearXNG server you already run", "すでに動かしている SearXNG サーバーを使う")}</summary>
      <OwnServer settings={settings} override={override} onSaved={() => void load("GET")} />
    </details>;
    if (working) return <p className="pv-note">{t("This can take a few minutes. It continues if you leave this page.", "数分かかることがあります。この画面を離れても続きます。")}</p>;
    const failed = box.state === "failed" && <p className="pv-result" role="alert">{t("Setup did not finish.", "準備が完了しませんでした。")} {box.error}</p>;
    if (searxngReady || box.managed) return <>
      <div className="pv-actions">
        {stopped ? consent(t("Start again", "もう一度起動する")) : <button type="button" className="secondary" disabled={check === "checking"} onClick={() => void runCheck()}>{check === "checking" ? t("Checking…", "確認中…") : t("Check", "確認")}</button>}
        {box.managed && !removing && <button type="button" className="text-button pv-remove" disabled={busy || !settings.canEdit} onClick={() => setRemoving(true)}>{t("Delete SearXNG", "SearXNG を削除")}</button>}
      </div>
      {failed}
      {removing && <div className="pv-confirm" role="group" aria-label={t("Delete SearXNG", "SearXNG を削除")}>
        <p>{inUse === "searxng"
          ? t("Web search stops working and SearXNG is deleted from this server. You can set it up again at any time.", "ウェブ検索が使えなくなり、SearXNG をこのサーバーから削除します。あとからもう一度準備できます。")
          : t("SearXNG is deleted from this server. You can set it up again at any time.", "SearXNG をこのサーバーから削除します。あとからもう一度準備できます。")}</p>
        <div className="pv-actions">
          <button type="button" className="danger" disabled={busy} onClick={() => void change("DELETE")}>{t("Delete", "削除する")}</button>
          <button ref={(node) => node?.focus()} type="button" className="secondary" disabled={busy} onClick={() => setRemoving(false)}>{t("Cancel", "キャンセル")}</button>
        </div>
      </div>}
      <CheckLine check={check} />
      {!box.managed && own}
    </>;
    return <>
      {failed}
      {box.canSetUp ? <>
        <ul className="pv-note search-consent">
          <li>{box.method === "native"
            ? t("Downloads SearXNG and the Python it needs (about 170 MB) into CreateCode's own folder on this server, and runs it only while CreateCode's server runs. Other computers cannot reach it.", "SearXNG と、動かすのに必要な Python（合わせて約170MB）を、このサーバーの CreateCode 専用フォルダーに入れます。CreateCode のサーバーが動いている間だけ動き、ほかのPCからは使えません。")
            : t("Downloads SearXNG and runs it in a container on this server. Other computers cannot reach it.", "SearXNG をダウンロードし、このサーバーのコンテナで動かします。ほかのPCからは使えません。")}</li>
          <li>{t("Search terms go from SearXNG to outside search sites.", "検索する言葉は、SearXNG から外部の検索サイトへ送られます。")}</li>
        </ul>
        <div className="pv-actions">{consent(box.state === "failed" ? t("Try again", "もう一度試す") : t("Agree and turn on", "同意して使い始める"))}</div>
      </> : <p className="pv-result" role="status">{t("It cannot be set up automatically on this kind of system. Use a SearXNG server you already run, or another service.", "この種類のサーバーでは自動で準備できません。すでに動かしている SearXNG サーバーか、ほかのサービスを使ってください。")}</p>}
      {own}
    </>;
  }

  function searxngState(): { text: string; tone?: "warn" | "error" } {
    if (working) return { text: steps[box!.step] ?? t("Setting up…", "準備中…") };
    if (box?.state === "failed") return { text: t("Setup failed", "準備に失敗"), tone: "error" };
    if (stopped) return { text: t("Stopped", "停止中"), tone: "warn" };
    return { text: "" };
  }

  const searxngDetail = override
    ? t("Set by the SEARXNG_URL environment variable", "環境変数 SEARXNG_URL で指定")
    : box?.managed ? (box.method === "native" ? t("Runs on this server", "このサーバーで動作") : t("Runs in a container on this server", "このサーバーのコンテナで動作"))
      : savedURL || t("Standard. Free, no API key", "標準。無料、APIキー不要");
  const listed = setup ? ["searxng", ...setup.services.map((service) => service.id)] : [];

  return <section className="search-settings" aria-label={t("Web search", "ウェブ検索")}>
    {!setup && !setupError && <p className="pv-note" role="status">{t("Loading search settings…", "検索の設定を読み込み中…")}</p>}
    {setupError && <div className="pv-actions">
      <p className="pv-result" role="alert">{setupError}</p>
      <button type="button" className="secondary" disabled={busy} onClick={() => void change("GET")}>{t("Reload", "再読み込み")}</button>
    </div>}
    {setup && <>
      {setup.problem && <p className="pv-result" role="alert">{setup.problem}</p>}
      {setup.fixedBy && <p className="pv-note" role="status">{setup.fixedBy === "environment"
        ? t("The server's CREATECODE_SEARCH_PROVIDER environment variable decides the service, so it cannot be changed here.", "サーバーの環境変数 CREATECODE_SEARCH_PROVIDER で決まっているため、ここでは変えられません。")
        : t("The tools configuration decides the service, so it cannot be changed here.", "ツール設定ファイルで決まっているため、ここでは変えられません。")}</p>}
      {!inUse && !setup.problem && !working && <p className="pv-note">{t("Web search is off. Turn on SearXNG, or choose another service.", "ウェブ検索はまだ使えません。標準の SearXNG を使い始めるか、ほかのサービスを選んでください。")}</p>}
      <ul className="pv-list">
        {inUse && !listed.includes(inUse) && <li className="pv-row"><div className="pv-head"><span className="pv-name search-other">{nameOf(inUse)}</span><span className="pv-in-use">{t("In use", "使用中")}</span></div></li>}
        {row("searxng", searxngDetail, searxngState(), searxngReady && !working && !stopped, searxngBody())}
        {setup.services.map((service) => service.custom ? row(service.id,
          `${safeProviderHost(service.custom.url)}${service.keySource ? t(" · Key saved", "・キー保存済み") : ""}`, { text: "" }, true,
          <CustomService service={service} inUse={service.id === inUse} busy={busy} canEdit={settings.canEdit} changeKey={(method, key) => changeService(service.id, method, key)} change={(method, input) => changeCustom(method, service.id, input)} />) : row(service.id,
          service.keySource === "environment" ? t("Key set on the server", "サーバー側でキー設定済み") : service.keySource === "saved" ? t("Key saved", "キー保存済み") : t("Needs an API key", "APIキーが必要"),
          { text: "" }, !!service.keySource,
          <KeyedService service={service} inUse={service.id === inUse} busy={busy} canEdit={settings.canEdit} canChange={canChange} change={(method, key) => changeService(service.id, method, key)} />))}
        {settings.canEdit && <li className="pv-row" data-service="new">
          <div className="pv-head">
            <button type="button" className="pv-toggle" aria-expanded={open === NEW} aria-controls={open === NEW ? "search-service-new" : undefined} onClick={() => setOpen(open === NEW ? "" : NEW)}>
              <ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />
              <span className="pv-text"><span className="pv-name">{t("Not in the list", "一覧にないサービス")}<small>{t("Connect any search service with its API URL", "APIのURLを入力して、好きな検索サービスをつなぐ")}</small></span></span>
            </button>
            {open !== NEW && <button type="button" className="secondary" aria-label={t("Add a service", "サービスを追加")} onClick={() => setOpen(NEW)}>{t("Add", "追加")}</button>}
          </div>
          {open === NEW && <div className="pv-body" id="search-service-new">
            <SearchServiceForm initial={NEW_SEARCH_SERVICE} busy={busy} onCancel={() => setOpen("")} onSave={(input) => changeCustom("POST", "", input)} />
          </div>}
        </li>}
      </ul>
    </>}
  </section>;
}

/** A service the user added: try it, change its key or its settings, or delete it. */
function CustomService({ service, inUse, busy, canEdit, changeKey, change }: {
  service: SearchService;
  inUse: boolean;
  busy: boolean;
  canEdit: boolean;
  changeKey: (method: "PUT" | "DELETE", key?: string) => Promise<string>;
  change: (method: "PUT" | "DELETE", input?: CustomSearchInput) => Promise<string>;
}) {
  const { t } = useI18n();
  const [mode, setMode] = useState<"view" | "key" | "edit" | "delete">("view");
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const [check, setCheck] = useState<SearchCheckView | "checking">();
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  const go = (next: typeof mode) => { setError(""); setKey(""); setCheck(undefined); setMode(next); };
  const settle = (problem: string) => { if (!alive.current) return; if (problem) setError(problem); else go("view"); };
  if (!canEdit || !service.custom) return <p className="pv-note" role="status">{t("Admin access is required to change search services.", "検索サービスを変えるには管理者権限が必要です。")}</p>;

  if (mode === "edit") return <SearchServiceForm editing hasKey={!!service.keySource} initial={{ name: service.name, ...service.custom }} busy={busy} onCancel={() => go("view")}
    onSave={async (input) => { const problem = await change("PUT", input); if (!problem) settle(""); return problem; }} />;
  if (mode === "key") return <form className="pv-form" onSubmit={(event) => { event.preventDefault(); if (key.trim() && !busy) { const value = key.trim(); setKey(""); void changeKey("PUT", value).then(settle); } }}>
    <label className="pv-field">{t("API key", "APIキー")}
      <input ref={(node) => { if (node && !node.dataset.seen) { node.dataset.seen = "true"; node.focus(); } }} type="password" aria-label={t(`${service.name} API key`, `${service.name} の APIキー`)} autoComplete="new-password" spellCheck={false} value={key} disabled={busy} placeholder={t("Paste the key", "キーを貼り付け")} onChange={(event) => setKey(event.currentTarget.value)} />
    </label>
    <div className="pv-actions">
      <button type="submit" className="primary" disabled={busy || !key.trim()}>{busy ? t("Saving…", "保存中…") : t("Save and use", "保存して使う")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => go("view")}>{t("Cancel", "キャンセル")}</button>
      {service.keySource && <button type="button" className="text-button pv-remove" disabled={busy} onClick={() => void changeKey("DELETE").then(settle)}>{t("Remove key", "キーを外す")}</button>}
    </div>
    {error && <p className="pv-result" role="alert">{error}</p>}
  </form>;
  return <>
    <div className="pv-actions">
      <button type="button" className="secondary" disabled={busy || check === "checking"} onClick={() => { setCheck("checking"); void checkSearch({ service: service.id }).then((result) => { if (alive.current) setCheck(result); }); }}>{check === "checking" ? t("Checking…", "確認中…") : t("Check", "確認")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => go("key")}>{service.keySource ? t("Replace key", "キーを変える") : t("Add a key", "キーを追加")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => go("edit")}>{t("Edit", "編集")}</button>
      {mode !== "delete" && <button type="button" className="text-button pv-remove" disabled={busy} onClick={() => go("delete")}>{t("Delete service", "サービスを削除")}</button>}
    </div>
    {mode === "delete" && <div className="pv-confirm" role="group" aria-label={t(`Delete ${service.name}`, `${service.name} を削除`)}>
      <p>{inUse ? t("Its settings and key are deleted from this server, and searches stop using it.", "設定とキーをこのサーバーから削除し、このサービスでの検索を止めます。") : t("Its settings and key are deleted from this server.", "設定とキーをこのサーバーから削除します。")}</p>
      <div className="pv-actions">
        <button type="button" className="danger" disabled={busy} onClick={() => void change("DELETE").then(settle)}>{t("Delete", "削除する")}</button>
        <button ref={(node) => node?.focus()} type="button" className="secondary" disabled={busy} onClick={() => go("view")}>{t("Cancel", "キャンセル")}</button>
      </div>
    </div>}
    {error && <p className="pv-result" role="alert">{error}</p>}
    <CheckLine check={check} service={service.name} noKey={!service.keySource} />
  </>;
}

/** One service reached with an API key: save it, try it, replace it, or remove it. */
function KeyedService({ service, inUse, busy, canEdit, canChange, change }: {
  service: SearchService;
  inUse: boolean;
  busy: boolean;
  canEdit: boolean;
  canChange: boolean;
  change: (method: "PUT" | "DELETE", key?: string) => Promise<string>;
}) {
  const { t } = useI18n();
  const name = serviceNames[service.id] ?? service.id;
  const [key, setKey] = useState("");
  const [replacing, setReplacing] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [error, setError] = useState("");
  const [check, setCheck] = useState<SearchCheckView | "checking">();
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  if (!canEdit) return <p className="pv-note" role="status">{t("Admin access is required to change search services.", "検索サービスを変えるには管理者権限が必要です。")}</p>;

  async function runCheck() {
    setCheck("checking");
    const result = await checkSearch({ service: service.id });
    if (alive.current) setCheck(result);
  }
  async function save() {
    const value = key.trim();
    if (!value || busy) return;
    setKey("");
    setError("");
    const problem = await change("PUT", value);
    if (!alive.current) return;
    if (problem) { setError(problem); return; }
    setReplacing(false);
    void runCheck();
  }

  if (!service.keySource || replacing) return <form className="pv-form" onSubmit={(event) => { event.preventDefault(); void save(); }}>
    <label className="pv-field">{t("API key", "APIキー")}
      <input ref={(node) => { if (node && !node.dataset.seen) { node.dataset.seen = "true"; node.focus(); } }} type="password" aria-label={t(`${name} API key`, `${name} の APIキー`)} autoComplete="new-password" spellCheck={false} value={key} disabled={busy} placeholder={t("Paste the key", "キーを貼り付け")} onChange={(event) => setKey(event.currentTarget.value)} />
    </label>
    <div className="pv-actions">
      <button type="submit" className="primary" disabled={busy || !key.trim()}>{busy ? t("Saving…", "保存中…") : canChange ? t("Save and use", "保存して使う") : t("Save", "保存")}</button>
      {replacing && <button type="button" className="secondary" disabled={busy} onClick={() => { setKey(""); setReplacing(false); }}>{t("Cancel", "キャンセル")}</button>}
      {service.keyURL && <a href={service.keyURL} target="_blank" rel="noreferrer">{t(`Get a key from ${name}`, `${name} でキーを取得`)}</a>}
    </div>
    <p className="pv-note">{t(`The key is stored on this server only. Search terms are sent to ${name}.`, `キーはこのサーバーにだけ保存します。検索する言葉は ${name} に送られます。`)}</p>
    {error && <p className="pv-result" role="alert">{error}</p>}
  </form>;

  return <>
    <div className="pv-actions">
      <button type="button" className="secondary" disabled={busy || check === "checking"} onClick={() => void runCheck()}>{check === "checking" ? t("Checking…", "確認中…") : t("Check", "確認")}</button>
      {service.keySource === "saved" && <>
        <button type="button" className="secondary" disabled={busy} onClick={() => { setRemoving(false); setCheck(undefined); setReplacing(true); }}>{t("Replace key", "キーを変える")}</button>
        {!removing && <button type="button" className="text-button pv-remove" disabled={busy} onClick={() => setRemoving(true)}>{t("Remove key", "キーを外す")}</button>}
      </>}
    </div>
    <p className="pv-note">{t("A check runs one real search, which counts toward your plan.", "確認では実際に1回検索します（契約の利用回数に含まれます）。")}</p>
    {removing && <div className="pv-confirm" role="group" aria-label={t(`Remove the ${name} key`, `${name} のキーを外す`)}>
      <p>{inUse ? t("Web search stops using this service. The key cannot be restored.", "このサービスでの検索を止めます。外したキーは元に戻せません。") : t("The key is deleted from this server and cannot be restored.", "このサーバーからキーを削除します。元に戻せません。")}</p>
      <div className="pv-actions">
        <button type="button" className="danger" disabled={busy} onClick={() => void change("DELETE").then((problem) => { if (!alive.current) return; setRemoving(false); setCheck(undefined); setError(problem); })}>{t("Remove key", "キーを外す")}</button>
        <button ref={(node) => node?.focus()} type="button" className="secondary" disabled={busy} onClick={() => setRemoving(false)}>{t("Cancel", "キャンセル")}</button>
      </div>
    </div>}
    {error && <p className="pv-result" role="alert">{error}</p>}
    <CheckLine check={check} service={name} />
  </>;
}

async function checkSearch(target: { url: string } | { service: string }): Promise<SearchCheckView> {
  try {
    return searchCheckView(await json<unknown>("/search/check", "POST", target));
  } catch (reason) {
    return { ok: false, status: 0, count: 0, message: errorText(reason), url: "" };
  }
}

function CheckLine({ check, service = "", noKey = false }: { check?: SearchCheckView | "checking"; /** Name of a service reached with a key. */ service?: string; noKey?: boolean }) {
  const { t } = useI18n();
  if (!check || check === "checking") return null;
  if (check.ok) return <p className="pv-result" role="status">{t(`Connected. Results from a test search: ${check.count}.`, `接続できました。試しの検索で ${check.count} 件見つかりました。`)}</p>;
  if (service) return <p className="pv-result" role="alert">{check.status === 401 || check.status === 403
    ? noKey ? t(`${service} needs an API key.`, `${service} には APIキーが必要です。`) : t(`${service} rejected the API key.`, `${service} が APIキーを拒否しました。`)
    : check.status === 429 ? t(`${service} says its limit is reached. Try again later or check your plan.`, `${service} の利用上限に達しています。時間をおくか、契約内容を確認してください。`)
      : check.status === 200 ? t("It answered, but not in the expected format. Check the API format and the field names.", "応答はありましたが、形式が合いません。APIの形式と項目名を確認してください。")
      : check.status ? t(`${service} returned HTTP ${check.status}.`, `${service} がエラーを返しました（HTTP ${check.status}）。`)
        : t(`Could not reach ${service}.`, `${service} に接続できませんでした。`)}</p>;
  return <p className="pv-result" role="alert">{check.message || t("The test search failed.", "試しの検索に失敗しました。")}</p>;
}

function OwnServer({ settings, override, onSaved }: { settings: ReturnType<typeof useBehaviourSettings>; override: boolean; onSaved: () => void }) {
  const { t } = useI18n();
  const [draft, setDraft] = useState<string>();
  const [check, setCheck] = useState<SearchCheckView | "checking">();
  if (settings.loading) return <p className="pv-note" role="status">{t("Loading search settings…", "検索の設定を読み込み中…")}</p>;
  if (settings.loadError || !settings.snapshot) return <div className="pv-actions">
    <p className="pv-result" role="alert">{t("Could not load search settings.", "検索の設定を読み込めませんでした。")} {settings.loadError}</p>
    <button type="button" className="secondary" onClick={settings.reload}>{t("Retry loading", "再読み込み")}</button>
  </div>;
  const saved = settings.snapshot.value;
  const url = draft ?? saved.searxngURL;
  const issue = searxngUrlIssue(url);
  const changes = behaviourChanges(saved, { ...saved, searxngURL: url });
  const dirty = changes.searxngURL !== undefined;

  async function save() {
    if (settings.saving || issue || !dirty) return;
    if (await settings.save(changes)) { setDraft(undefined); setCheck(undefined); onSaved(); }
  }

  return <form className="pv-form" onSubmit={(event) => { event.preventDefault(); void save(); }}>
    {override && <p className="pv-result" role="status">{t("The server's SEARXNG_URL environment variable is set and takes priority over this value.", "サーバーの環境変数 SEARXNG_URL が設定されており、この値より優先されます。")}</p>}
    <label className="pv-field">{t("Server address", "サーバーのアドレス")}
      <input type="url" inputMode="url" spellCheck={false} autoComplete="off" placeholder="https://search.example.com" value={url} disabled={!settings.canEdit || settings.saving}
        aria-invalid={issue ? true : undefined} aria-describedby={issue ? "searxng-url-error" : "searxng-url-help"} onChange={(event) => { setDraft(event.target.value); setCheck(undefined); }} />
    </label>
    {issue
      ? <p className="pv-result" id="searxng-url-error" role="alert">{t("Enter an http or https URL.", "http または https のURLを入力してください。")}</p>
      : <p className="pv-note" id="searxng-url-help">{t("JSON output must be enabled in its settings.yml. Save an empty address to stop using it.", "サーバーの settings.yml でJSON出力を有効にしてください。空で保存すると、使うのをやめます。")}</p>}
    <div className="pv-actions">
      <button type="submit" className="primary" disabled={settings.saving || !settings.canEdit || !!issue || !dirty}>{settings.saving ? t("Saving…", "保存中…") : t("Save", "保存")}</button>
      <button type="button" className="secondary" disabled={check === "checking" || !!issue || !url.trim()} onClick={() => { setCheck("checking"); void checkSearch({ url: url.trim() }).then(setCheck); }}>{check === "checking" ? t("Checking…", "確認中…") : t("Check connection", "接続を確認")}</button>
    </div>
    {settings.saveError && <p className="pv-result" role="alert">{settings.saveError === "conflict" ? t("Settings changed elsewhere. The latest values were loaded; review them before saving again.", "設定が別の場所で変更されています。最新の値を読み込みました。確認してから保存してください。") : settings.saveError}</p>}
    {!settings.saveError && settings.notice === "saved" && !dirty && <p className="pv-result" role="status">{t("Saved.", "保存しました。")}</p>}
    <CheckLine check={check} />
  </form>;
}
