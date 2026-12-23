import { useCallback, useEffect, useState } from "react";
import { diagnostics, json, setDiagnostics, type Diagnostics } from "../../api";
import { useI18n } from "../../i18n";

type AdminSummary = {
  runs_by_status: Record<string, number>;
  total_runs: number;
  intents: number;
  intent_errors: number;
  pending_intents: number;
  tools: Array<{ tool: string; count: number; errors: number }>;
};

export function DiagnosticsPanel() {
  const { language, t } = useI18n();
  const [state, setState] = useState<Diagnostics>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [adminSummary, setAdminSummary] = useState<AdminSummary>();
  const [adminError, setAdminError] = useState("");
  const [adminBusy, setAdminBusy] = useState(false);
  const diagnosticsEnabled = Boolean(state?.enabled || state?.serverEnabled);

  const refresh = useCallback(async () => {
    try {
      setState(await diagnostics());
      setError("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    }
  }, []);

  useEffect(() => { void refresh(); }, [refresh]);

  async function toggle() {
    if (!state || busy) return;
    setBusy(true);
    setError("");
    try { setState(await setDiagnostics(!diagnosticsEnabled)); }
    catch (reason) { setError(reason instanceof Error ? reason.message : String(reason)); }
    finally { setBusy(false); }
  }

  async function loadAdminSummary() {
    if (adminBusy) return;
    setAdminBusy(true);
    setAdminError("");
    try { setAdminSummary(await json<AdminSummary>("/admin/summary")); }
    catch (reason) { setAdminError(reason instanceof Error ? reason.message : String(reason)); }
    finally { setAdminBusy(false); }
  }

  function download() {
    if (!state) return;
    const blob = new Blob([JSON.stringify(state, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = "createcode-diagnostics.json";
    anchor.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
  }

  return (
    <section className="settings-section" aria-label={t("Diagnostics", "診断") }>
      <h3>{t("Log collection and review", "ログ記録と確認")}</h3>
      <p>{t("When enabled, failed connection and API metadata is kept temporarily in the desktop app, even while disconnected. When connected, the server can also record API requests and Go application logs; text and JSON bodies are capped at 4 KB per direction and credential-like fields are redacted. Desktop entries omit bodies, headers, and the server URL. The combined view and download contain up to 1,000 entries. Buffers clear when diagnostics are enabled again or their app/server process restarts. Review the downloaded file before sharing it.", "有効にすると、未接続中も失敗した接続・API通信の概要をデスクトップアプリ内に一時記録します。接続中はサーバー側のAPI要求とGoアプリケーションログも記録できます。テキスト・JSON本文は送受信それぞれ最大4KBで、認証情報と思われる項目を伏せます。デスクトップ側の記録には本文・ヘッダー・サーバーURLを含めません。画面とダウンロードに含まれる記録は新しいものから最大1,000件です。診断を再度有効にするかアプリ／サーバーを再起動すると、それぞれの記録を消去します。共有前にダウンロードしたファイルを確認してください。")}</p>
      <div className="settings-inline-actions">
        <button type="button" className={diagnosticsEnabled ? "secondary" : "primary"} disabled={!state || busy} onClick={() => void toggle()}>
          {diagnosticsEnabled ? t("Turn diagnostics off", "診断を停止") : t("Turn diagnostics on", "診断を開始")}
        </button>
        <button type="button" className="secondary" disabled={!state?.entries.length} onClick={download}>{t("Download log", "ログをダウンロード")}</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => void refresh()}>{t("Refresh", "更新")}</button>
      </div>
      {error && <p className="field-error" role="alert">{error}</p>}
      <p role="status">
        {state?.enabled ? t("Desktop recording on", "デスクトップ記録中") : t("Desktop recording off", "デスクトップ記録停止中")}
        {" · "}{state?.entries.length ?? 0} / 1000
        {" · "}{state?.serverAvailable === false ? t("Server capture unavailable", "サーバー記録は利用不可") : state?.serverEnabled ? t("Server recording on", "サーバー記録中") : t("Server recording off", "サーバー記録停止中")}
      </p>
      {state?.serverAvailable === false && <p role="note">{t("The server capture state is unknown while server diagnostics are unavailable. Its recorder may still be on; reconnect with an authorized connection and switch diagnostics off to stop it. Desktop connection diagnostics continue locally without request bodies.", "サーバーの診断情報を取得できない間は、サーバー側の記録状態を確認できません。記録が続いている可能性があるため、権限のある接続で再接続して診断を停止してください。デスクトップ側では本文を保存せず、接続の概要だけを記録します。")}</p>}
      <ol className="diagnostics-list" aria-label={t("Recent diagnostics", "最近の診断記録")}>
        {state?.entries.slice().reverse().map((entry, index) => (
          <li key={`${entry.at}-${entry.requestId || entry.kind}-${index}`}>
            <time dateTime={entry.at}>{new Date(entry.at).toLocaleTimeString(language === "ja" ? "ja-JP" : "en-US")}</time>
            {entry.kind === "api" ? <>
              <code>{entry.source === "desktop" ? t("Desktop", "デスクトップ") : t("Server", "サーバー")} · {entry.method} {entry.path} · {entry.status || "—"} · {entry.durationMs ?? 0} ms · {entry.requestBytes ?? 0} → {entry.responseBytes ?? 0} B · {entry.requestId}{entry.message ? ` · ${entry.message}` : ""}{entry.inProgress ? t(" · streaming", " · 通信中") : ""}{entry.truncated ? " · truncated" : ""}</code>
              {(entry.requestBody || entry.responseBody) && <details>
                <summary>{t("Payload details", "本文の詳細")}</summary>
                {entry.requestBody && <pre>{t("Request", "リクエスト")}{"\n"}{entry.requestBody}</pre>}
                {entry.responseBody && <pre>{t("Response", "レスポンス")}{"\n"}{entry.responseBody}</pre>}
              </details>}
            </> : <code>{entry.message}{entry.truncated ? " · truncated" : ""}</code>}
          </li>
        ))}
      </ol>
      <section className="settings-section admin-summary" aria-labelledby="admin-summary-title">
        <h3 id="admin-summary-title">{t("Run overview", "実行の概要")}</h3>
        <p>{t("Read-only totals from the server run ledger. This view does not contain terminal output or full conversation content and requires an administrator connection.", "サーバーの実行台帳にある件数のみを表示します。ターミナル出力や会話全文は含みません。管理者接続が必要です。")}</p>
        <div className="settings-inline-actions">
          <button type="button" className="secondary" disabled={adminBusy} onClick={() => void loadAdminSummary()}>{adminBusy ? t("Loading…", "読み込み中…") : adminSummary ? t("Refresh overview", "概要を更新") : t("Load overview", "概要を表示")}</button>
        </div>
        {adminError && <p className="field-error" role="alert">{adminError}</p>}
        {adminSummary && <>
          <p role="status">{t("Runs", "実行数")}: {adminSummary.total_runs} · {t("Tool actions", "ツール操作")}: {adminSummary.intents} · {t("Errors", "エラー")}: {adminSummary.intent_errors} · {t("Pending review", "確認待ち")}: {adminSummary.pending_intents}</p>
          <ul className="admin-summary-statuses">{Object.entries(adminSummary.runs_by_status).sort(([a], [b]) => a.localeCompare(b)).map(([status, count]) => <li key={status}><span>{status}</span><strong>{count}</strong></li>)}</ul>
          {adminSummary.tools.length > 0 && <ol className="admin-summary-tools" aria-label={t("Tool usage", "ツール使用状況")}>{adminSummary.tools.map((tool) => <li key={tool.tool}><code>{tool.tool}</code><span>{tool.count} · {t("errors", "エラー")} {tool.errors}</span></li>)}</ol>}
        </>}
      </section>
    </section>
  );
}
