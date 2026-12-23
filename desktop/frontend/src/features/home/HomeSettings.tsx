import { useI18n } from "../../i18n";
import { useEffect, useRef, useState } from "react";
import SettingsFold from "../settings/SettingsFold";
import { UISettingsConflictError } from "./homeSettingsModel";
import type { UISettings } from "./homeSettingsModel";
export { defaultUISettings, UISettingsConflictError } from "./homeSettingsModel";
export type { UISettings } from "./homeSettingsModel";
export default function HomeSettings({
  value,
  onSave,
}: {
  value: UISettings;
  onSave: (value: UISettings) => Promise<void>;
}) {
  const { t } = useI18n();
  const [draft, setDraft] = useState(value);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [conflict, setConflict] = useState<UISettings>();
  const previousValue = useRef(value);
  useEffect(() => {
    if (JSON.stringify(draft) === JSON.stringify(previousValue.current)) setDraft(value);
    previousValue.current = value;
  }, [value]);
  return (
    <>
    <SettingsFold id="home-and-history" title={t("Home and history", "ホームと履歴")}>
    <form
      onSubmit={async (event) => {
        event.preventDefault();
        setBusy(true);
        setError("");
        setSaved(false);
        try {
          await onSave(draft);
          setConflict(undefined);
          setSaved(true);
        } catch (error) {
          if (error instanceof UISettingsConflictError) setConflict(error.latest);
          setError(error instanceof UISettingsConflictError ? t(error.message, "サーバー側の設定が変更されました。最新の内容を確認してください。") : error instanceof Error ? error.message : String(error));
        } finally {
          setBusy(false);
        }
      }}
    >
      <label>
        {t("Keep read notifications (days)", "既読通知を保持する日数")}
        <input
          type="number"
          min={1}
          max={3650}
          required
          value={draft.notificationRetentionDays}
          onChange={(event) => {
            setDraft({
              ...draft,
              notificationRetentionDays: Number(event.target.value),
            });
            setSaved(false);
          }}
        />
      </label>
      <p>{t("Unread notifications and task logs are retained independently.", "未読通知とタスクのログは別々に保持されます。")}</p>
      <label>
        {t("News feed URL", "ニュースフィードのURL")}
        <input
          type="url"
          value={draft.newsFeedURL}
          placeholder="https://example.com/feed.xml"
          onChange={(event) => {
            setDraft({ ...draft, newsFeedURL: event.target.value });
            setSaved(false);
          }}
        />
      </label>
      <label className="check-label">
        <input
          type="checkbox"
          checked={draft.restoreTabs}
          onChange={(event) => {
            setDraft({ ...draft, restoreTabs: event.target.checked });
            setSaved(false);
          }}
        />
        {t("Restore tabs and workspace layout", "タブと作業パネルの配置を復元")}
      </label>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {conflict && (
        <div className="settings-conflict" role="group" aria-label={t("Settings conflict resolution", "設定の競合を解決")}>
          <p>{t("The server has a newer version. Your unsaved edits are still held above.", "サーバーには新しい設定があります。未保存の編集内容は上に保持されています。")}</p>
          <button type="button" className="secondary" onClick={() => { setDraft(conflict); setConflict(undefined); setError(""); }}>
            {t("Use server version", "サーバーの設定を使用")}
          </button>
          <button type="button" className="secondary" onClick={async () => {
            setBusy(true);
            setError("");
            try { await onSave(draft); setConflict(undefined); setSaved(true); }
            catch (reason) { if (reason instanceof UISettingsConflictError) setConflict(reason.latest); setError(reason instanceof Error ? reason.message : String(reason)); }
            finally { setBusy(false); }
          }} disabled={busy}>
            {t("Keep my edits and replace server version", "編集内容でサーバーの設定を上書き")}
          </button>
        </div>
      )}
      <button className="secondary" disabled={busy || !!conflict}>
        {busy ? t("Saving…", "保存中…") : t("Save Home preferences", "ホームの設定を保存")}
      </button>
      {saved && <p role="status">{t("Preferences saved.", "設定を保存しました。")}</p>}
    </form>
    </SettingsFold>
    </>
  );
}
