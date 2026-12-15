import { useEffect, useRef, useState } from "react";
import { ChevronRight } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { behaviourChanges, parseSearchSetup, searchCheckView, searxngEnvironmentOverride, searxngUrlIssue } from "./behaviourModel";
import type { SearchCheckView, SearchSetup } from "./behaviourModel";
import { useBehaviourSettings } from "./useBehaviourSettings";

const POLL_MS = 2000;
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
  const mounted = useRef(true);
  const working = setup?.searxng.state === "working";

  async function load(method: "GET" | "POST" | "DELETE") {
    try {
      const next = parseSearchSetup(await json<unknown>("/search/setup", method));
      if (!mounted.current) return false;
      setSetup(next);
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

  async function runCheck() {
    setCheck("checking");
    const result = await checkSearch("");
    if (mounted.current) setCheck(result);
  }

  const savedURL = settings.snapshot?.value.searxngURL ?? "";
  const override = settings.snapshot ? searxngEnvironmentOverride(settings.snapshot.raw) : false;
  const box = setup?.searxng;
  const usesSearxng = setup?.provider === "searxng";
  const service = setup ? serviceNames[setup.provider] ?? setup.provider : "";
  const stopped = usesSearxng && !override && !!box?.managed && !box.running;
  const steps: Record<string, string> = {
    download: t("Downloading SearXNG… (1 of 3)", "SearXNG をダウンロード中…（1/3）"),
    start: t("Starting SearXNG… (2 of 3)", "SearXNG を起動中…（2/3）"),
    verify: t("Running a test search… (3 of 3)", "試しに検索中…（3/3）"),
  };
  const consent = (label: string) => <button type="button" className="primary" disabled={busy || !settings.canEdit} onClick={() => void change("POST")}>{label}</button>;

  function body() {
    if (!setup || !box) return null;
    if (box.state === "working") return <>
      <p className="search-state" role="status">{steps[box.step] ?? t("Setting up…", "準備中…")}</p>
      <p className="pv-note">{t("This can take a few minutes. It continues if you leave this page.", "数分かかることがあります。この画面を離れても続きます。")}</p>
    </>;
    if (setup.provider) return <>
      <div className="search-head">
        <p className="search-state">{service}{usesSearxng && <small>{override
          ? t("Set by the SEARXNG_URL environment variable", "環境変数 SEARXNG_URL で指定")
          : box.managed ? t("Runs in a container on this server", "このサーバーのコンテナで動作") : savedURL}</small>}</p>
        <span className="pv-state" data-tone={stopped ? "warn" : undefined}>{stopped ? t("Stopped", "停止中") : t("In use", "使用中")}</span>
      </div>
      {!usesSearxng && <p className="pv-note">{t("Chosen in the server's environment or tools configuration.", "サーバーの環境変数かツール設定で選ばれています。")}</p>}
      {usesSearxng && <div className="pv-actions">
        {stopped ? consent(t("Start again", "もう一度起動する")) : <button type="button" className="secondary" disabled={check === "checking"} onClick={() => void runCheck()}>{check === "checking" ? t("Checking…", "確認中…") : t("Check", "確認")}</button>}
        {box.managed && !removing && <button type="button" className="text-button pv-remove" disabled={busy || !settings.canEdit} onClick={() => setRemoving(true)}>{t("Stop using it", "使うのをやめる")}</button>}
      </div>}
      {box.state === "failed" && <p className="pv-result" role="alert">{t("Setup did not finish.", "準備が完了しませんでした。")} {box.error}</p>}
      {removing && <div className="pv-confirm" role="group" aria-label={t("Stop using SearXNG", "SearXNG を使うのをやめる")}>
        <p>{t("Web search stops working and the SearXNG container is deleted. You can set it up again at any time.", "ウェブ検索が使えなくなり、SearXNG のコンテナを削除します。あとからもう一度準備できます。")}</p>
        <div className="pv-actions">
          <button type="button" className="danger" disabled={busy} onClick={() => void change("DELETE")}>{t("Delete", "削除する")}</button>
          <button ref={(node) => node?.focus()} type="button" className="secondary" disabled={busy} onClick={() => setRemoving(false)}>{t("Cancel", "キャンセル")}</button>
        </div>
      </div>}
      <CheckLine check={check} />
    </>;
    return <>
      <p className="search-state">{t("Web search is off", "ウェブ検索はまだ使えません")}</p>
      {box.state === "failed" && <p className="pv-result" role="alert">{t("Setup did not finish.", "準備が完了しませんでした。")} {box.error}</p>}
      <p className="pv-note">{t("The default is SearXNG, a free search program that needs no API key.", "標準では、APIキーのいらない無料の検索ソフト SearXNG を使います。")}</p>
      {box.runtimeReady ? <>
        <ul className="pv-note search-consent">
          <li>{t("Downloads SearXNG and runs it in a container on this server. Other computers cannot reach it.", "SearXNG をダウンロードし、このサーバーのコンテナで動かします。ほかのPCからは使えません。")}</li>
          <li>{t("Search terms go from SearXNG to outside search sites.", "検索する言葉は、SearXNG から外部の検索サイトへ送られます。")}</li>
        </ul>
        <div className="pv-actions">{consent(box.state === "failed" ? t("Try again", "もう一度試す") : t("Agree and turn on", "同意して使い始める"))}</div>
      </> : <>
        <p className="pv-result" role="status">{box.runtime
          ? t("Docker is installed but not running. Start it, then check again.", "Docker が起動していません。起動してから、もう一度確認してください。")
          : t("It runs in Docker, which was not found on this server.", "動かすには Docker が必要ですが、このサーバーに見つかりません。")}</p>
        <div className="pv-actions">
          <button type="button" className="secondary" disabled={busy} onClick={() => void change("GET")}>{busy ? t("Checking…", "確認中…") : t("Check again", "もう一度確認")}</button>
          {!box.runtime && <a href="https://docs.docker.com/get-started/get-docker/" target="_blank" rel="noreferrer">{t("Get Docker", "Docker を入手")}</a>}
        </div>
      </>}
    </>;
  }

  return <section className="search-settings" aria-label={t("Web search", "ウェブ検索")}>
    {!setup && !setupError && <p className="pv-note" role="status">{t("Loading search settings…", "検索の設定を読み込み中…")}</p>}
    {setupError && <div className="pv-actions">
      <p className="pv-result" role="alert">{setupError}</p>
      <button type="button" className="secondary" disabled={busy} onClick={() => void change("GET")}>{t("Reload", "再読み込み")}</button>
    </div>}
    {setup?.problem && <p className="pv-result" role="alert">{setup.problem}</p>}
    {setup && <div className="pv-default">{body()}</div>}
    <details className="pv-advanced settings-disclosure">
      <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t("Use your own SearXNG server", "自分の SearXNG サーバーを使う")}</summary>
      <OwnServer settings={settings} override={override} onSaved={() => void load("GET")} />
    </details>
  </section>;
}

async function checkSearch(url: string): Promise<SearchCheckView> {
  try {
    return searchCheckView(await json<unknown>("/search/check", "POST", { url }));
  } catch (reason) {
    return { ok: false, status: 0, count: 0, message: errorText(reason), url: "" };
  }
}

function CheckLine({ check }: { check?: SearchCheckView | "checking" }) {
  const { t } = useI18n();
  if (!check || check === "checking") return null;
  if (check.ok) return <p className="pv-result" role="status">{t(`Connected. Results from a test search: ${check.count}.`, `接続できました。試しの検索で ${check.count} 件見つかりました。`)}</p>;
  return <p className="pv-result" role="alert">{check.message || t("Could not reach SearXNG.", "SearXNGに接続できませんでした。")}</p>;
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
      <button type="button" className="secondary" disabled={check === "checking" || !!issue || !url.trim()} onClick={() => { setCheck("checking"); void checkSearch(url.trim()).then(setCheck); }}>{check === "checking" ? t("Checking…", "確認中…") : t("Check connection", "接続を確認")}</button>
    </div>
    {settings.saveError && <p className="pv-result" role="alert">{settings.saveError === "conflict" ? t("Settings changed elsewhere. The latest values were loaded; review them before saving again.", "設定が別の場所で変更されています。最新の値を読み込みました。確認してから保存してください。") : settings.saveError}</p>}
    {!settings.saveError && settings.notice === "saved" && !dirty && <p className="pv-result" role="status">{t("Saved.", "保存しました。")}</p>}
    <CheckLine check={check} />
  </form>;
}
