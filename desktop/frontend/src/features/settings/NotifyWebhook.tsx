import { useCallback, useEffect, useState } from "react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { errorText } from "./extensionsModel";

type Webhook = { configured: boolean; source: "environment" | "secret-store" | "none" };

/** The address the notify tool posts to, such as a Slack incoming webhook. */
export function NotifyWebhook() {
  const { t } = useI18n();
  const [webhook, setWebhook] = useState<Webhook>();
  const [manage, setManage] = useState(false);
  const [url, setURL] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const load = useCallback(async () => {
    try {
      const [current, settings] = await Promise.all([json<Webhook>("/notify/webhook"), json<{ canEditUserConfig?: boolean }>("/settings")]);
      setWebhook(current);
      setManage(settings.canEditUserConfig === true);
    } catch (reason) {
      setError(errorText(reason));
    }
  }, []);
  useEffect(() => { void load(); }, [load]);

  async function change(method: "PUT" | "DELETE") {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const next = await json<Webhook>("/notify/webhook", method, method === "PUT" ? { webhookSecret: url } : undefined);
      setWebhook(next);
      setURL("");
      setNotice(method === "PUT" ? t("Webhook saved.", "Webhookを保存しました。")
        : next.configured ? t("The saved webhook was removed. An environment setting is still active.", "保存したWebhookを削除しました。環境変数の設定は引き続き有効です。")
        : t("The saved webhook was removed.", "保存したWebhookを削除しました。"));
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy(false);
    }
  }

  const fixed = webhook?.source === "environment";
  const state = fixed ? t("Set by CREATECODE_NOTIFY_WEBHOOK.", "環境変数 CREATECODE_NOTIFY_WEBHOOK で設定されています。")
    : webhook?.configured ? t("A webhook is saved. Its URL is not shown again.", "Webhookを保存済みです。URLは再表示しません。")
    : webhook ? t("Not set.", "未設定です。") : "";
  return <section className="settings-section notify-webhook" aria-labelledby="notify-webhook-title">
    <h3 id="notify-webhook-title">{t("Post to Slack", "Slack への通知")}</h3>
    <p>{t("Where the agent posts when you approve a notification. Works with Slack incoming webhooks and compatible services. A project can set its own in .createcode/notify.json.", "エージェントの通知を承認したときの送り先です。Slack の Incoming Webhook と、互換のあるサービスで使えます。プロジェクトに .createcode/notify.json があれば、そちらが優先されます。")}</p>
    {error && <p role="alert" className="field-error">{error}</p>}
    <p role="status">{notice || state}</p>
    {manage && !fixed && <>
      <label>{t("Webhook URL", "WebhookのURL")}
        <input type="password" autoComplete="new-password" spellCheck={false} placeholder="https://hooks.slack.com/services/..." value={url} disabled={busy} onChange={(event) => setURL(event.target.value)} />
      </label>
      <div className="settings-inline-actions">
        <button type="button" className="secondary" disabled={busy || !url.trim()} onClick={() => void change("PUT")}>{busy ? t("Saving…", "保存中…") : t("Save webhook", "Webhookを保存")}</button>
        {webhook?.source === "secret-store" && <button type="button" className="secondary" disabled={busy} onClick={() => void change("DELETE")}>{t("Remove saved webhook", "保存したWebhookを削除")}</button>}
      </div>
    </>}
  </section>;
}
