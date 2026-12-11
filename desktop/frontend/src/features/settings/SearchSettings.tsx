import { useEffect, useRef, useState } from "react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import {
  behaviourChanges,
  searchCheckView,
  searxngEnvironmentOverride,
  searxngUrlIssue,
  type SearchCheckView,
} from "./behaviourModel";
import { useBehaviourSettings } from "./useBehaviourSettings";

/**
 * SearXNG connection settings. The URL is saved to /api/v1/settings; the server
 * reports when the SEARXNG_URL environment variable overrides it. "Check
 * connection" calls POST /api/v1/search/check and names every failure.
 */
export function SearchSettings() {
  const { t } = useI18n();
  const settings = useBehaviourSettings("");
  const [url, setUrl] = useState("");
  const [initialised, setInitialised] = useState(false);
  const [checking, setChecking] = useState(false);
  const [check, setCheck] = useState<SearchCheckView>();
  const [checkError, setCheckError] = useState("");
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  useEffect(() => {
    if (!settings.snapshot || initialised) return;
    setUrl(settings.snapshot.value.searxngURL);
    setInitialised(true);
  }, [settings.snapshot, initialised]);

  const override = settings.snapshot ? searxngEnvironmentOverride(settings.snapshot.raw) : false;
  const issue = searxngUrlIssue(url);
  const changes = settings.snapshot ? behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, searxngURL: url }) : {};
  const dirty = settings.snapshot ? changes.searxngURL !== undefined : false;

  async function runCheck() {
    if (checking || issue || !url.trim()) return;
    setChecking(true);
    setCheck(undefined);
    setCheckError("");
    try {
      const result = searchCheckView(await json<unknown>("/search/check", "POST", { url: url.trim() }));
      if (mounted.current) setCheck(result);
    } catch (reason) {
      if (mounted.current) setCheckError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      if (mounted.current) setChecking(false);
    }
  }

  async function save() {
    if (settings.saving || issue || !settings.snapshot) return;
    const payload = behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, searxngURL: url });
    const saved = await settings.save(payload);
    if (saved) setCheck(undefined);
  }

  function reset() {
    setUrl(settings.snapshot?.value.searxngURL || "");
    setCheck(undefined);
    setCheckError("");
  }

  const statusText = (() => {
    if (settings.loadError) return t("Could not load search settings.", "検索の設定を読み込めませんでした。");
    if (settings.saveError === "conflict") return t("Settings changed elsewhere. The latest values were loaded; review them before saving again.", "設定が別の場所で変更されています。最新の値を読み込みました。確認してから保存してください。");
    if (settings.saveError) return settings.saveError;
    if (settings.notice === "saved") return t("Saved.", "保存しました。");
    return "";
  })();

  return (
    <section className="settings-phase4" aria-label={t("Web search", "ウェブ検索")}>
      <h3>{t("Web search", "ウェブ検索")}</h3>
      <p className="phase4-note">
        {t(
          "SearXNG is a self-hosted search server that returns web results in JSON. CreateCode uses it for the websearch tool when no other search provider is configured.",
          "SearXNGはJSONで検索結果を返す自前運用の検索サーバーです。他の検索プロバイダーが設定されていない場合、websearchツールはこれを使います。",
        )}
      </p>

      {settings.loading && <p className="phase4-status" role="status">{t("Loading search settings…", "検索の設定を読み込み中…")}</p>}
      {settings.loadError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load search settings.", "検索の設定を読み込めませんでした。")} {settings.loadError}</p>
          <button type="button" className="secondary" onClick={settings.reload}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}

      {!settings.loading && !settings.loadError && (
        <form
          onSubmit={(event) => { event.preventDefault(); void save(); }}
        >
          {override && (
            <div className="phase4-warning" role="status">
              <p>
                {t(
                  "The server's SEARXNG_URL environment variable is set and takes priority over this value. Change or remove it on the server and restart to use the URL saved here.",
                  "サーバーの環境変数 SEARXNG_URL が設定されており、この値より優先されます。ここに保存したURLを使うには、サーバー側の値を変更または削除して再起動してください。",
                )}
              </p>
            </div>
          )}

          <label>
            {t("SearXNG URL", "SearXNG URL")}
            <input
              type="url"
              inputMode="url"
              spellCheck={false}
              autoComplete="off"
              placeholder="http://127.0.0.1:8080"
              value={url}
              disabled={!settings.canEdit || settings.saving}
              aria-invalid={issue ? true : undefined}
              aria-describedby={issue ? "searxng-url-error" : undefined}
              onChange={(event) => { setUrl(event.target.value); setCheck(undefined); setCheckError(""); }}
            />
          </label>
          {issue && (
            <p className="field-error" id="searxng-url-error" role="alert">
              {t("Enter an http or https URL, or leave this empty to disable the SearXNG setting.", "http または https のURLを入力してください。空にするとSearXNGの設定を解除します。")}
            </p>
          )}
          <p className="phase4-status">
            {t("Leave this empty to clear the saved URL.", "空にすると保存済みのURLを解除します。")}
            {dirty ? ` ${t("Unsaved change.", "未保存の変更があります。")}` : ""}
          </p>

          <div className="phase4-actions">
            <button type="submit" className="primary" disabled={settings.saving || !settings.canEdit || !!issue || !dirty}>
              {settings.saving ? t("Saving…", "保存中…") : t("Save", "保存")}
            </button>
            <button type="button" disabled={!dirty || settings.saving} onClick={reset}>{t("Discard change", "変更を取り消す")}</button>
            <button
              type="button"
              disabled={checking || !!issue || !url.trim()}
              onClick={() => void runCheck()}
            >
              {checking ? t("Checking…", "確認中…") : t("Check connection", "接続を確認")}
            </button>
          </div>
          {statusText && <p className="phase4-status" role={settings.saveError ? "alert" : "status"}>{statusText}</p>}

          <div aria-live="polite">
            {check && (
              <p className={`phase4-status${check.ok ? " is-ok" : ""}`} role="status">
                {check.ok
                  ? t(
                      `Connected. ${check.count} result${check.count === 1 ? "" : "s"} came back.`,
                      `接続できました。${check.count}件の結果を取得しました。`,
                    )
                  : t("Could not reach SearXNG.", "SearXNGに接続できませんでした。")}
                {!check.ok && (check.message || check.status ? ` ${check.message}${check.status ? ` (${t("status", "ステータス")} ${check.status})` : ""}` : "")}
                {check.ok && check.url ? ` ${t("Checked", "確認先")}: ${check.url}` : ""}
              </p>
            )}
            {checkError && <p className="field-error" role="alert">{checkError}</p>}
          </div>
        </form>
      )}

      <details>
        <summary>{t("How to run SearXNG", "SearXNGの動かし方")}</summary>
        <p>
          {t(
            "Run SearXNG on the same computer and enable JSON output in settings.yml. A local instance keeps your searches off third-party search APIs.",
            "SearXNGを同じPCで動かし、settings.yml でJSON出力を有効にしてください。ローカルのインスタンスなら検索内容が外部の検索APIに渡りません。",
          )}
        </p>
        <p><span className="phase4-code">docker run -d --name searxng -p 127.0.0.1:8080:8080 searxng/searxng</span></p>
      </details>
    </section>
  );
}
