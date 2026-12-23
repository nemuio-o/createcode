import { useState } from "react";
import { json } from "../../api";
import { useI18n } from "../../i18n";

type UpdateResult = {
  configured: boolean;
  current: string;
  latest: string;
  updateAvailable: boolean;
  incomparable: boolean;
  cached: boolean;
  manifest?: {
    version: string;
    url: string;
    notes: string;
    publishedAt: string;
    sha256: string;
  };
};

export function UpdatesPanel() {
  const { t } = useI18n();
  const [state, setState] = useState<UpdateResult>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);

  async function check() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      setState(await json<UpdateResult>("/update?refresh=1"));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function copyCommand() {
    try {
      await navigator.clipboard.writeText("createcode update");
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      setError(t("Could not copy the command. Run `createcode update` in a terminal.", "コマンドをコピーできません。ターミナルで `createcode update` を実行してください。"));
    }
  }

  const status = !state
    ? ""
    : state.updateAvailable
      ? t("Update available", "更新があります")
      : state.incomparable
        ? t("Cannot compare versions", "バージョンを比較できません")
        : t("Up to date", "最新です");

  return (
    <section className="settings-section" aria-label={t("CreateCode updates", "CreateCodeの更新")}>
      <h3>{t("CreateCode updates", "CreateCodeの更新")}</h3>
      <p>{t("Check the latest GitHub release. Installation stays in the terminal so the running desktop app and server are not replaced underneath you.", "GitHubの最新リリースを確認します。インストールはターミナルで行い、実行中のデスクトップアプリとサーバーを置き換えません。")}</p>
      <div className="settings-inline-actions">
        <button type="button" className="primary" disabled={busy} onClick={() => void check()}>
          {busy ? t("Checking…", "確認中…") : t("Check for updates", "更新を確認")}
        </button>
        <button type="button" className="secondary" onClick={() => void copyCommand()}>
          {copied ? t("Copied", "コピーしました") : t("Copy update command", "更新コマンドをコピー")}
        </button>
      </div>
      {error && <p className="field-error" role="alert">{error}</p>}
      {state && (
        <p role="status">
          {t("Current", "現在")}: {state.current || "—"}
          {" · "}{t("Latest", "最新")}: {state.latest || "—"}
          {" · "}{status}
          {state.cached ? t(" · cached", " · キャッシュ") : ""}
        </p>
      )}
      {state?.manifest?.notes && <pre className="update-notes">{state.manifest.notes}</pre>}
      <p>{t("Run this in a terminal to install:", "インストールはターミナルで実行します:")} <code>createcode update</code></p>
      <p>{t("CreateCode is free software under the GNU AGPL-3.0-only. Source code:", "CreateCodeはGNU AGPL-3.0-onlyのフリーソフトウェアです。ソースコード:")} <code>github.com/nemuio-o/createcode</code></p>
    </section>
  );
}
