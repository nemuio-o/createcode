import { useEffect, useState } from "react";
import { APIError, request } from "../../api";
import { useI18n } from "../../i18n";
import { configSourceLabel, editableSettingFields, headerValue, isOverridden, safeProviderHost, settingsDraft } from "./modelSettings";
import type { EditableSetting, Settings, SettingsDraft } from "./modelSettings";

export function RuntimeSettingsEditor({ settings, onSaved }: { settings: Settings; onSaved: (settings: Settings) => void }) {
  const { t, language } = useI18n();
  const [draft, setDraft] = useState<SettingsDraft>(() => settingsDraft(settings));
  const [dirty, setDirty] = useState<Set<EditableSetting>>(() => new Set());
  const [reset, setReset] = useState<Set<EditableSetting>>(() => new Set());
  const [confirmEndpoint, setConfirmEndpoint] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [reloadRequired, setReloadRequired] = useState(false);

  // A default chosen above changes the saved values: follow them unless a field is being edited.
  useEffect(() => {
    if (!dirty.size) setDraft(settingsDraft(settings));
  }, [settings]);

  function updateField(key: EditableSetting, value: string) {
    setDraft((current) => ({ ...current, [key]: value }));
    setDirty((current) => new Set(current).add(key));
    setReset((current) => { const next = new Set(current); next.delete(key); return next; });
    setError("");
    setMessage("");
  }

  function resetField(key: EditableSetting) {
    setDraft((current) => ({ ...current, [key]: "" }));
    setDirty((current) => new Set(current).add(key));
    setReset((current) => new Set(current).add(key));
    setError("");
    setMessage("");
  }

  async function reload() {
    setSaving(true);
    setError("");
    try {
      const response = await request("/settings", "GET");
      const latest = JSON.parse(response.body) as Settings;
      latest.etag = headerValue(response.headers, "ETag");
      onSaved(latest);
      setDraft(settingsDraft(latest));
      setDirty(new Set());
      setReset(new Set());
      setConfirmEndpoint(false);
      setReloadRequired(false);
      setMessage(t("Settings reloaded. Review your changes before saving again.", "設定を再読み込みしました。内容を確認してから保存してください。"));
    } catch (loadFailure) {
      setError(loadFailure instanceof Error ? loadFailure.message : String(loadFailure));
    } finally {
      setSaving(false);
    }
  }

  async function save() {
    if (saving || reloadRequired || !settings.etag || !dirty.size || !settings.canEditUserConfig) return;
    if (dirty.has("baseURL") && !confirmEndpoint) return;
    const body: Record<string, string | number | null> = {};
    for (const key of dirty) {
      if (reset.has(key)) {
        body[key] = null;
        continue;
      }
      const value = draft[key].trim();
      if (key === "model" || key === "baseURL") {
        if (!value) {
          setError(t("Enter a value or use Reset to remove the user setting.", "値を入力するか、リセットでユーザー設定を解除してください。"));
          return;
        }
        body[key] = value;
      } else {
        if (!/^(0|[1-9]\d*)$/.test(value)) {
          setError(t("Enter a whole number in the supported range.", "範囲内の整数を入力してください。"));
          return;
        }
        const number = Number(value);
        if (!Number.isSafeInteger(number) || (key === "maxConcurrency" && number < 1)) {
          setError(t("Enter a whole number in the supported range.", "範囲内の整数を入力してください。"));
          return;
        }
        body[key] = number;
      }
    }
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = await request("/settings", "PUT", body, { "If-Match": settings.etag });
      const updated = JSON.parse(response.body) as Settings;
      updated.etag = headerValue(response.headers, "ETag");
      onSaved(updated);
      setDraft(settingsDraft(updated));
      setDirty(new Set());
      setReset(new Set());
      setConfirmEndpoint(false);
      setReloadRequired(false);
      setMessage(t("User settings saved.", "ユーザー設定を保存しました。"));
    } catch (saveFailure) {
      const isConflict = saveFailure instanceof APIError && saveFailure.status === 412;
      const outcomeUnknown = !(saveFailure instanceof APIError) || isConflict || saveFailure.reachable === false;
      if (outcomeUnknown) {
        setReloadRequired(true);
        setError(isConflict
          ? t("The config file changed elsewhere. Reload it before saving.", "設定ファイルが別の場所で変更されています。再読み込みしてから保存してください。")
          : t("The save outcome is unknown. Reload settings before trying again.", "保存結果を確認できません。再試行する前に設定を再読み込みしてください。"));
      } else {
        setError(saveFailure instanceof Error ? saveFailure.message : String(saveFailure));
      }
    } finally {
      setSaving(false);
    }
  }

  const canEdit = !!settings.canEditUserConfig && !!settings.etag && !saving;
  const effective: Record<EditableSetting, string> = {
    model: settings.model || t("Not set", "未設定"),
    baseURL: safeProviderHost(settings.baseURL),
    budgetTokens: typeof settings.budgetTokens === "number" ? (settings.budgetTokens > 0 ? `${settings.budgetTokens.toLocaleString()} ${t("tokens", "トークン")}` : t("Unlimited", "無制限")) : t("Unavailable", "取得できません"),
    budgetSteps: typeof settings.budgetSteps === "number" ? (settings.budgetSteps > 0 ? settings.budgetSteps.toLocaleString() : t("Task-size default", "タスクサイズ別の既定値")) : t("Unavailable", "取得できません"),
    maxConcurrency: typeof settings.maxConcurrency === "number" ? String(settings.maxConcurrency) : t("Unavailable", "取得できません"),
  };
  // One list: each row is the setting itself, showing its effective value and editable in place.
  return (
    <div className="models-overview-editor">
      {!settings.canEditUserConfig && <p className="models-overview-note" role="status">{t("Admin access is required to save user settings.", "ユーザー設定の保存には管理者権限が必要です。")}</p>}
      {!settings.etag && <p role="alert">{t("The server did not return a config version. Reload settings before editing.", "サーバーから設定バージョンを取得できません。再読み込みしてください。")}</p>}
      <div className="models-overview-edit-grid">
        <div className="models-overview-edit-field is-readonly">
          <span className="models-overview-edit-label">{t("Server profile", "サーバーのプロファイル")}</span>
          <span className="models-overview-edit-value">{settings.profile || t("Default", "既定")}{settings.configSources?.profile && <small className="models-overview-source">{t("Source: ", "設定元: ")}{configSourceLabel(settings.configSources.profile, language)}</small>}</span>
        </div>
        <div className="models-overview-edit-field is-readonly">
          <span className="models-overview-edit-label">{t("Provider credential", "認証情報")}</span>
          <span className="models-overview-edit-value">{settings.apiKeySet ? t("Configured on server", "サーバーに設定済み") : t("Not configured on server", "サーバーに未設定")}</span>
        </div>
        {editableSettingFields.map(({ key, label, type, min, help }) => {
          const source = settings.configSources?.[key];
          const overridden = isOverridden(source);
          const hiddenEndpoint = key === "baseURL" && !!settings.userConfig?.baseURL && /redacted/i.test(settings.userConfig.baseURL);
          const helpID = `models-setting-help-${key}`;
          const hasUserValue = !!settings.userConfig?.[key] || dirty.has(key);
          return (
            <label className="models-overview-edit-field" key={key} title={t(help[0], help[1])}>
              <span className="models-overview-edit-label">{t(label[0], label[1])}</span>
              <span className="models-overview-edit-control">
                <input aria-label={t(label[0], label[1])} aria-describedby={helpID} type={type} min={min} step={type === "number" ? 1 : undefined} value={draft[key]} disabled={!canEdit} placeholder={hiddenEndpoint ? t("Saved value contains hidden credentials", "保存済みの接続先には非表示の認証情報があります") : effective[key]} onChange={(event) => updateField(key, event.currentTarget.value)} />
                {hasUserValue && <button type="button" disabled={!canEdit} onClick={() => resetField(key)}>{t("Reset", "解除")}</button>}
              </span>
              <small className="sr-only" id={helpID}>{t(help[0], help[1])}</small>
              <small className={overridden ? "models-overview-source models-overview-override" : "models-overview-source"}>{t("Current: ", "現在: ")}{effective[key]}{source && <>{" · "}{t("Source: ", "設定元: ")}{configSourceLabel(source, language)}</>}{overridden && t(" (takes precedence; saving here does not change it)", "（優先中のため、ここでの保存は反映されません）")}</small>
              {hiddenEndpoint && <small>{t("The saved endpoint is left untouched unless you edit or reset it.", "入力を変更または解除しない限り、保存済みの接続先は変更されません。")}</small>}
            </label>
          );
        })}
      </div>
      {dirty.has("baseURL") && <label className="models-overview-confirm-endpoint"><input type="checkbox" checked={confirmEndpoint} onChange={(event) => setConfirmEndpoint(event.currentTarget.checked)} />{t("I confirm this endpoint change. The server may send its configured provider credential to this host on the next request.", "接続先の変更を確認しました。次の要求でサーバーに設定された認証情報がこのホストへ送信される場合があります。")}</label>}
      {(dirty.size > 0 || reloadRequired) && <div className="models-overview-edit-actions">
        <button type="button" disabled={saving || (!dirty.size && !reloadRequired)} onClick={() => void reload()}>{saving ? t("Loading…", "読み込み中…") : t("Reload settings", "設定を再読み込み")}</button>
        <button type="button" disabled={saving || reloadRequired || !settings.canEditUserConfig || !settings.etag || !dirty.size || (dirty.has("baseURL") && !confirmEndpoint)} onClick={() => void save()}>{saving ? t("Saving…", "保存中…") : t("Save settings", "設定を保存")}</button>
      </div>}
      {error && <p role="alert">{error}</p>}
      {message && <p role="status">{message}</p>}
    </div>
  );
}
