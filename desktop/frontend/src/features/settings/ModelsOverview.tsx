import { useI18n } from "../../i18n";
import { useEffect, useState } from "react";
import { ChevronRight, RefreshCw } from "lucide-react";
import { APIError, json, request } from "../../api";

type ModelEntry = { id: string; name: string; group: string; free: boolean; vision: boolean };
type EditableSetting = "model" | "baseURL" | "budgetTokens" | "budgetSteps" | "maxConcurrency";
type UserConfig = Partial<Record<EditableSetting, string | null>>;
type Settings = { baseURL: string; model: string; profile: string; apiKeySet: boolean; maxConcurrency?: number; budgetTokens?: number; budgetSteps?: number; configSources?: Record<string, string>; userConfig?: UserConfig; canEditUserConfig?: boolean; etag?: string };
type SettingsDraft = Record<EditableSetting, string>;
type ProviderChoice = { id: string; name: string; baseURL: string; model: string; modelName: string; keyURL?: string; keyConfigured: boolean };

const editableSettingFields: Array<{ key: EditableSetting; label: [string, string]; type: "text" | "url" | "number"; min?: number; help: [string, string] }> = [
  { key: "model", label: ["Default model", "既定モデル"], type: "text", help: ["Used for the next request unless a project, profile, or environment setting overrides it.", "プロジェクト・プロファイル・環境変数による上書きがなければ、次の要求から使います。"] },
  { key: "baseURL", label: ["Provider endpoint", "プロバイダー接続先"], type: "url", help: ["Credentials and query strings are rejected. Store credentials in environment variables.", "資格情報とクエリ文字列は保存できません。認証情報は環境変数に設定してください。"] },
  { key: "budgetTokens", label: ["Token stop threshold", "トークン停止しきい値"], type: "number", min: 0, help: ["0 disables the token threshold. Changes apply to the next request.", "0はトークン上限なしです。次の要求から反映します。"] },
  { key: "budgetSteps", label: ["Tool and turn limit", "ツール実行・ターン上限"], type: "number", min: 0, help: ["0 uses the task-size default. Changes apply to the next request.", "0はタスクサイズ別の既定値です。次の要求から反映します。"] },
  { key: "maxConcurrency", label: ["Maximum concurrent runs", "最大同時実行数"], type: "number", min: 1, help: ["Requires a server restart to take effect.", "反映にはサーバーの再起動が必要です。"] },
];

function settingsDraft(settings: Settings): SettingsDraft {
  const source = settings.userConfig || {};
  const rawBaseURL = source.baseURL || "";
  return {
    model: source.model || "",
    baseURL: /redacted/i.test(rawBaseURL) ? "" : rawBaseURL,
    budgetTokens: source.budgetTokens || "",
    budgetSteps: source.budgetSteps || "",
    maxConcurrency: source.maxConcurrency || "",
  };
}

function headerValue(headers: Record<string, string>, wanted: string) {
  return Object.entries(headers).find(([name]) => name.toLowerCase() === wanted.toLowerCase())?.[1] || "";
}

function parseModels(value: unknown): ModelEntry[] {
  if (!value || typeof value !== "object" || !Array.isArray((value as { items?: unknown }).items)) throw new Error("The server returned an invalid model catalog.");
  const items = (value as { items: unknown[] }).items;
  if (items.some((item) => !item || typeof item !== "object" || typeof (item as ModelEntry).id !== "string" || typeof (item as ModelEntry).name !== "string" || typeof (item as ModelEntry).group !== "string" || typeof (item as ModelEntry).free !== "boolean")) throw new Error("The server returned an invalid model catalog.");
  return items as ModelEntry[];
}

function safeProviderHost(baseURL: string) {
  try {
    const parsed = new URL(baseURL);
    return parsed.protocol === "https:" || parsed.protocol === "http:" ? parsed.host : "Configured endpoint";
  } catch {
    return "Configured endpoint";
  }
}

function configSourceLabel(source: string | undefined, language: "en" | "ja") {
  const labels: Record<string, [string, string]> = {
    environment: ["Environment variable", "環境変数"],
    "project profile": ["Server launch folder profile", "サーバー起動フォルダーのプロファイル"],
    "user profile": ["User profile", "ユーザーのプロファイル"],
    project: ["Server launch folder config", "サーバー起動フォルダーの設定"],
    user: ["User config", "ユーザー設定"],
    default: ["Built-in default", "組み込みの既定値"],
  };
  if (!source) return "";
  return labels[source]?.[language === "ja" ? 1 : 0] ?? (language === "ja" ? "サーバーが返した設定元" : "Server-reported source");
}

function configOverrideAction(field: "endpoint" | "model", source: string | undefined, language: "en" | "ja") {
  const key = field === "endpoint" ? "base_url" : "model";
  const env = field === "endpoint" ? "CREATECODE_BASE_URL" : "CREATECODE_MODEL";
  if (source === "environment") {
    return language === "ja"
      ? `サーバーの起動環境にある ${env} を変更または削除し、CreateCodeサーバーを再起動してください。`
      : `Change or remove ${env} in the server's launch environment, then restart the CreateCode server.`;
  }
  if (source === "project" || source === "project profile") {
    const profile = source === "project profile" ? `profile.<active profile>.${key}` : key;
    return language === "ja"
      ? `サーバーの起動時作業フォルダー内にある .createcode/config を開き、${profile} を変更または削除してください。`
      : `Open .createcode/config in the server's launch workspace and change or remove ${profile}.`;
  }
  if (source === "user profile") {
    return language === "ja"
      ? `ユーザー設定ファイル（通常は ~/.createcode/config）にある profile.<active profile>.${key} を変更または削除してください。`
      : `Change or remove profile.<active profile>.${key} in the user config file (usually ~/.createcode/config).`;
  }
  if (source === "user") {
    return language === "ja"
      ? `設定 > モデル > ユーザー設定を編集 で${field === "endpoint" ? "接続先" : "既定モデル"}を変更またはリセットしてください。`
      : `Change or reset ${field} in Settings > Models > Edit user-level settings.`;
  }
  return language === "ja" ? "有効な設定元を確認し、その設定を変更してください。" : "Check the active configuration source and change that setting.";
}

function providerError(error: unknown, language: "en" | "ja") {
  const message = error instanceof Error ? error.message : String(error);
  const status = message.match(/models endpoint returned (\d{3})/i)?.[1];
  if (status === "401") return language === "ja" ? "プロバイダーで認証が拒否されました（HTTP 401）。サーバーの認証情報を確認してください。" : "The provider rejected authentication (HTTP 401). Check the credential configured on the server.";
  if (status === "403") return language === "ja" ? "プロバイダーでアクセスが拒否されました（HTTP 403）。モデルの権限を確認してください。" : "The provider denied access (HTTP 403). Check the account's model permissions.";
  if (status) return language === "ja" ? `モデル取得先がHTTP ${status}を返しました。` : `The provider model endpoint returned HTTP ${status}.`;
  return language === "ja" ? `モデルの利用状況を更新できませんでした。 ${message}` : `Could not refresh model availability. ${message}`;
}

function ProviderSetup({ settings, onSaved, onAvailabilityChecked }: { settings: Settings; onSaved: (settings: Settings) => void; onAvailabilityChecked: (ids: string[]) => void }) {
  const { t, language } = useI18n();
  const [providers, setProviders] = useState<ProviderChoice[]>([]);
  const [providerID, setProviderID] = useState("");
  const [apiKey, setAPIKey] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [connectionError, setConnectionError] = useState("");
  const [expanded, setExpanded] = useState(() => !settings.apiKeySet);

  async function loadProviders() {
    setLoading(true);
    setError("");
    try {
      const result = await json<{ items: ProviderChoice[] }>("/providers", "GET");
      if (!Array.isArray(result.items) || result.items.some((item) => !item || typeof item.id !== "string" || typeof item.name !== "string" || typeof item.baseURL !== "string" || typeof item.model !== "string" || typeof item.modelName !== "string" || (item.keyURL !== undefined && typeof item.keyURL !== "string") || typeof item.keyConfigured !== "boolean")) throw new Error("The server returned an invalid provider list.");
      setProviders(result.items);
      setProviderID((current) => current || result.items.find((item) => item.baseURL === settings.baseURL)?.id || "commandcode");
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => { void loadProviders(); }, []);

  async function connectProvider() {
    if (saving || !settings.canEditUserConfig || !settings.etag || !providerID || !apiKey.trim()) return;
    setSaving(true);
    setError("");
    setMessage("");
    try {
      await request("/providers/setup", "PUT", { provider: providerID, apiKey: apiKey.trim() }, { "If-Match": settings.etag });
      const settingsResponse = await request("/settings", "GET");
      const updated = JSON.parse(settingsResponse.body) as Settings;
      updated.etag = headerValue(settingsResponse.headers, "ETag");
      onSaved(updated);
      setAPIKey("");
      await loadProviders();
      const preset = providers.find((item) => item.id === providerID);
      setMessage(t(`API key saved. Default model: ${preset?.modelName || "configured"}. No prompt was sent.`, `APIキーを保存しました。既定モデル: ${preset?.modelName || "設定済み"}。プロンプトは送信していません。`));
      setConnectionError("");
      try {
        const result = await json<{ ids: unknown }>("/models/refresh", "POST");
        if (!Array.isArray(result?.ids) || result.ids.some((id) => typeof id !== "string")) throw new Error("The provider returned an invalid model list.");
        const ids = result.ids as string[];
        onAvailabilityChecked(ids);
        if (preset && !ids.includes(preset.model)) {
          setMessage(t(`The provider model list was reached, but the default model ${preset.model} is not available to this account. Check model access or choose an available model below. Tool use was not tested.`, `プロバイダーのモデル一覧には接続できましたが、既定モデル ${preset.model} はこのアカウントの一覧にありません。モデル利用権限を確認するか、下の設定から利用可能なモデルを選んでください。ツール実行は未確認です。`));
        } else {
          setMessage(t(`Server default provider access confirmed by its model list. Default model: ${preset?.modelName || "configured"}. Tool use was not tested.`, `サーバー既定設定のモデル一覧を取得できました。既定モデル: ${preset?.modelName || "設定済み"}。ツール実行は未確認です。`));
        }
      } catch (checkFailure) {
        const detail = checkFailure instanceof Error ? checkFailure.message : String(checkFailure);
        setConnectionError(t(`The key was saved, but the connection check failed: ${detail}`, `APIキーは保存しましたが、接続確認に失敗しました: ${detail}`));
      }
    } catch (failure) {
      const uncertain = !(failure instanceof APIError) || failure.status === 412 || failure.reachable === false;
      setAPIKey("");
      if (uncertain) {
        try {
          const response = await request("/settings", "GET");
          const latest = JSON.parse(response.body) as Settings;
          latest.etag = headerValue(response.headers, "ETag");
          onSaved(latest);
          await loadProviders();
          setError(t("The result was uncertain. Settings were reloaded; check the saved-key status before retrying.", "保存結果が不明なため設定を再読み込みしました。再試行前にキーの保存状態を確認してください。"));
        } catch {
          setError(t("The result was uncertain. Reload settings before retrying.", "保存結果が不明です。再試行前に設定を再読み込みしてください。"));
        }
      } else setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setSaving(false);
    }
  }

  const selected = providers.find((item) => item.id === providerID);
  const overriddenFields = ([
    ["endpoint", settings.configSources?.baseURL],
    ["model", settings.configSources?.model],
  ] as const).filter(([, source]) => source && source !== "user" && source !== "default");
  return <details className="models-overview-provider-setup settings-disclosure" open={expanded} onToggle={(event) => setExpanded(event.currentTarget.open)}>
    <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t("Connect an AI provider", "AIプロバイダーを接続")}</summary>
    <p className="models-overview-note">{t("Choose a provider and enter its API key. CreateCode supplies the endpoint and default model. Saving stores the key on this server and requests the provider's model list to check access; it does not send a prompt. Environment, project, or profile settings may override these defaults.", "プロバイダーを選んでAPIキーを入力してください。接続先と既定モデルはCreateCodeが設定します。保存するとキーがこのサーバーに保存され、接続確認のためプロバイダーのモデル一覧を取得します。プロンプトは送信しません。環境変数・プロジェクト・プロファイルの設定が優先される場合があります。")}</p>
    {overriddenFields.length > 0 && <div className="models-overview-override" role="status">
      <p>{t(`The server startup context currently overrides ${overriddenFields.map(([field, source]) => `${field} (${configSourceLabel(source, language)})`).join(" and ")}. Saving this provider changes user-level defaults only; conversations can resolve settings from their own workspace.`, `サーバー起動時の設定で${overriddenFields.map(([field, source]) => `${field}（${configSourceLabel(source, language)}）`).join("・")}が上書きされています。このproviderを保存するとユーザー既定値が変わります。会話では各作業場所の設定が使われる場合があります。`)}</p>
      <ul>{overriddenFields.map(([field, source]) => <li key={`${field}:${source}`}>{configOverrideAction(field, source, language)}</li>)}</ul>
    </div>}
    {!settings.canEditUserConfig && <p role="status">{t("Admin access is required to save a provider key.", "プロバイダーキーの保存には管理者権限が必要です。")}</p>}
    {!settings.etag && <p role="alert">{t("The server did not return a settings version. Reload settings before connecting.", "設定バージョンを取得できません。接続前に設定を再読み込みしてください。")}</p>}
    <div className="models-overview-provider-fields">
      <label>{t("Provider", "プロバイダー")}<select aria-label={t("Provider", "プロバイダー")} value={providerID} disabled={loading || saving || !settings.canEditUserConfig} onChange={(event) => { setProviderID(event.currentTarget.value); setMessage(""); setConnectionError(""); }}><option value="">{loading ? t("Loading providers…", "読み込み中…") : t("Choose a provider", "プロバイダーを選択")}</option>{providers.map((item) => <option key={item.id} value={item.id}>{item.name}{item.keyConfigured ? ` · ${t("key saved", "キー保存済み")}` : ""}</option>)}</select></label>
      <label>{t("API key", "APIキー")}<input aria-label={t("API key", "APIキー")} type="password" autoComplete="new-password" spellCheck={false} value={apiKey} disabled={loading || saving || !settings.canEditUserConfig || !providerID} onChange={(event) => { setAPIKey(event.currentTarget.value); setError(""); setMessage(""); }} placeholder={t("Paste your provider API key", "プロバイダーのAPIキーを貼り付け")} /></label>
    </div>
    {selected?.keyURL && <p className="models-overview-provider-key-help"><a href={selected.keyURL} target="_blank" rel="noreferrer">{t(`Get an API key from ${selected.name}`, `${selected.name}でAPIキーを取得`)}</a><span>{t("The provider may require account setup or billing.", "プロバイダー側でアカウント登録や支払い設定が必要な場合があります。")}</span></p>}
    {selected && <small className="models-overview-provider-default">{t("Default model: ", "既定モデル: ")}<code>{selected.modelName}</code></small>}
    <div className="models-overview-edit-actions"><button type="button" disabled={loading || saving} onClick={() => void loadProviders()}>{t("Refresh status", "状態を更新")}</button><button type="button" disabled={loading || saving || !settings.canEditUserConfig || !settings.etag || !providerID || !apiKey.trim()} onClick={() => void connectProvider()}>{saving ? t("Saving…", "保存中…") : t("Save provider and key", "プロバイダーとキーを保存")}</button></div>
    {error && <p role="alert">{error}</p>}{message && <p role="status">{message}</p>}{connectionError && <p role="alert">{connectionError}</p>}
  </details>;
}

function RuntimeSettingsEditor({ settings, onSaved }: { settings: Settings; onSaved: (settings: Settings) => void }) {
  const { t, language } = useI18n();
  const [draft, setDraft] = useState<SettingsDraft>(() => settingsDraft(settings));
  const [dirty, setDirty] = useState<Set<EditableSetting>>(() => new Set());
  const [reset, setReset] = useState<Set<EditableSetting>>(() => new Set());
  const [confirmEndpoint, setConfirmEndpoint] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [reloadRequired, setReloadRequired] = useState(false);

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
    <section className="models-overview-editor" aria-labelledby="models-runtime-heading">
      <h4 id="models-runtime-heading">{t("Connection and limits", "接続と上限")}</h4>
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
          const isOverridden = !!source && source !== "user" && source !== "default";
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
              <small className={isOverridden ? "models-overview-source models-overview-override" : "models-overview-source"}>{t("Current: ", "現在: ")}{effective[key]}{source && <>{" · "}{t("Source: ", "設定元: ")}{configSourceLabel(source, language)}</>}{isOverridden && t(" (takes precedence; saving here does not change it)", "（優先中のため、ここでの保存は反映されません）")}</small>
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
    </section>
  );
}

export function ModelsOverview({ onModelSelected, activeConversationModel }: {
  onModelSelected?: (model: ModelEntry) => void;
  activeConversationModel?: { model: string; source: string };
}) {
  const { t, language } = useI18n();
  const [models, setModels] = useState<ModelEntry[]>([]);
  const [settings, setSettings] = useState<Settings>();
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [availableIDs, setAvailableIDs] = useState<Set<string>>();
  const [liveModelIDs, setLiveModelIDs] = useState<string[]>([]);
  const [checkedAt, setCheckedAt] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const [refreshError, setRefreshError] = useState("");
  const [modelQuery, setModelQuery] = useState("");
  const [providerFilter, setProviderFilter] = useState("all");
  const [savingModelID, setSavingModelID] = useState("");
  const [modelSaveError, setModelSaveError] = useState("");
  const [modelSaveMessage, setModelSaveMessage] = useState("");
  const [modelSettingsReloadRequired, setModelSettingsReloadRequired] = useState(false);
  const [uncertainModelID, setUncertainModelID] = useState("");
  const providers = [...new Set(models.map((model) => model.group))].sort((a, b) => a.localeCompare(b));
  const visibleModels = models.filter((model) => {
    const query = modelQuery.trim().toLocaleLowerCase();
    return (providerFilter === "all" || model.group === providerFilter) && (!query || `${model.name} ${model.id} ${model.group}`.toLocaleLowerCase().includes(query));
  });
  const conversationModelSource = (source: string) => ({
    config: t("workspace or user configuration", "作業場所またはユーザー設定"),
    agent: t("selected Agent", "選択中のAgent"),
    session: t("conversation setting", "会話の設定"),
    flag: t("server command-line option", "サーバーの起動オプション"),
    env: t("server environment variable", "サーバーの環境変数"),
  }[source] || source);

  useEffect(() => {
    const controller = new AbortController();
    let current = true;
    setLoading(true);
    setLoadError("");
    void Promise.allSettled([
      json<unknown>("/models", "GET", undefined, undefined, controller.signal),
      request("/settings", "GET", undefined, undefined, controller.signal),
    ]).then(([catalogResult, settingsResult]) => {
      if (!current) return;
      const errors: string[] = [];
      if (catalogResult.status === "fulfilled") {
        try { setModels(parseModels(catalogResult.value)); }
        catch (error) { errors.push(error instanceof Error ? error.message : String(error)); }
      } else errors.push(catalogResult.reason instanceof Error ? catalogResult.reason.message : String(catalogResult.reason));
      if (settingsResult.status === "fulfilled") {
        const settings = JSON.parse(settingsResult.value.body) as Settings;
        settings.etag = headerValue(settingsResult.value.headers, "ETag");
        setSettings(settings);
      }
      else errors.push(settingsResult.reason instanceof Error ? settingsResult.reason.message : String(settingsResult.reason));
      setLoadError(errors.join(" "));
    }).finally(() => { if (current) setLoading(false); });
    return () => { current = false; controller.abort(); };
  }, []);

  async function refreshAvailability() {
    if (refreshing) return;
    setRefreshing(true);
    setRefreshError("");
    try {
      const result = await json<{ ids: unknown }>("/models/refresh", "POST");
      if (!Array.isArray(result?.ids) || result.ids.some((id) => typeof id !== "string")) throw new Error("The provider returned an invalid model list.");
      setAvailableIDs(new Set(result.ids));
      setLiveModelIDs(result.ids);
      setCheckedAt(new Date().toLocaleString());
    } catch (error) {
      setRefreshError(providerError(error, language));
    } finally {
      setRefreshing(false);
    }
  }

  async function selectLiveModel(modelID: string) {
    if (!settings || !settings.canEditUserConfig || !settings.etag || savingModelID || settings.model === modelID) return;
    setSavingModelID(modelID);
    setModelSaveError("");
    setModelSaveMessage("");
    try {
      const response = await request("/settings", "PUT", { model: modelID }, { "If-Match": settings.etag });
      const updated = JSON.parse(response.body) as Settings;
      updated.etag = headerValue(response.headers, "ETag");
      setSettings(updated);
      const selected = models.find((item) => item.id === modelID) || { id: modelID, name: modelID, group: safeProviderHost(settings.baseURL), free: false, vision: false };
      onModelSelected?.(selected);
      setModelSaveMessage(t("Default model saved. Capabilities for this provider-listed model are unknown until tested.", "既定モデルを保存しました。このモデルの機能は個別に確認できていません。"));
    } catch (error) {
      setModelSettingsReloadRequired(true);
      setUncertainModelID(modelID);
      setModelSaveError(t("The save result is uncertain. Reload settings before trying again.", "保存結果を確認できません。再試行する前に設定を再読み込みしてください。"));
    } finally {
      setSavingModelID("");
    }
  }

  async function reloadModelSettings() {
    try {
      const response = await request("/settings", "GET");
      const updated = JSON.parse(response.body) as Settings;
      updated.etag = headerValue(response.headers, "ETag");
      setSettings(updated);
      setModelSettingsReloadRequired(false);
      setUncertainModelID("");
      setModelSaveError("");
      setModelSaveMessage(t(updated.model === uncertainModelID ? "The selected model was saved." : "Settings reloaded. The model selection was not confirmed as saved.", updated.model === uncertainModelID ? "選択したモデルが保存されていました。" : "設定を再読み込みしました。モデルの保存は確認できませんでした。"));
    } catch (error) {
      setModelSaveError(t("Settings could not be reloaded. Do not retry until the connection is restored.", "設定を再読み込みできません。接続が復旧するまで再試行しないでください。"));
    }
  }

  return (
    <section className="models-overview" aria-label={t("Models and providers", "モデルとプロバイダー")}>
      <div className="models-overview-heading">
        <h3>{t("Models and providers", "モデルとプロバイダー")}</h3>
        <button type="button" className="secondary" disabled={loading || refreshing} onClick={() => void refreshAvailability()}><RefreshCw size={14} aria-hidden="true" />{refreshing ? t("Checking…", "確認中…") : t("Refresh availability", "利用状況を更新")}</button>
      </div>
      {activeConversationModel && <p className="models-overview-current-context" role="status">
        {t("Current conversation: ", "現在の会話: ")}<code>{activeConversationModel.model}</code>
        {t(" · from ", "・設定元: ")}{conversationModelSource(activeConversationModel.source)}
      </p>}
      {settings && <ProviderSetup settings={settings} onSaved={setSettings} onAvailabilityChecked={(ids) => { setAvailableIDs(new Set(ids)); setLiveModelIDs(ids); }} />}
      {loading && <p role="status">{t("Loading model configuration…", "モデル設定を読み込み中…")}</p>}
      {loadError && <p role="alert">{t("Could not load all model settings.", "モデル設定の一部を読み込めませんでした。")} {loadError}</p>}
      {settings && <RuntimeSettingsEditor settings={settings} onSaved={setSettings} />}
      <details className="models-overview-about settings-disclosure">
        <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t("About these values", "これらの値について")}</summary>
        <p className="models-overview-note">{t("Provider settings and connection checks on this page use the server startup context. A selected conversation can have separate workspace/profile settings, so its provider endpoint and key may differ; its effective model appears at the top. Availability checks do not validate that conversation's endpoint or credential, and do not verify tool calling.", "このページのプロバイダー設定と接続確認はサーバー起動時の設定を使います。会話には別の作業場所/プロファイル設定が適用される場合があり、接続先やAPIキーが異なることがあります。会話の実効モデルは上に表示します。利用状況の確認では会話側の接続先や認証情報を検証せず、ツール呼び出しの動作も確認しません。")}</p>
        <p className="models-overview-note">{t("Model fallback and a global effort default are not configured by this server API. The selected model remains explicit; no fallback request is started automatically.", "このサーバーでは代替モデルと共通の推論量は設定されていません。選択されたモデルが使われ、代替リクエストは自動で送信されません。")}</p>
        <p className="models-overview-note">{t("These values are stored for this server account. Environment, project, or profile settings may take precedence. Credentials are not editable here.", "このサーバーアカウントのユーザー設定に保存します。環境変数・プロジェクト・プロファイルの設定が優先される場合があります。認証情報はここでは編集できません。")}</p>
        <p className="models-overview-note">{t("Limits can also be set on the server with CREATECODE_BUDGET / CREATECODE_STEPS or budget.tokens / budget.steps. A provider response admitted below the token threshold may exceed it; zero steps uses task-size defaults.", "上限はサーバー側の CREATECODE_BUDGET / CREATECODE_STEPS または budget.tokens / budget.steps でも設定できます。トークンしきい値未満で開始した要求の応答により、実使用量が上限を超える場合があります。ステップ 0 はタスクサイズ別の既定値を使います。")}</p>
      </details>

      {refreshError && <p role="alert">{refreshError}</p>}
      {liveModelIDs.length > 0 && <section className="models-overview-live-models" aria-label={t("Models returned by provider", "プロバイダーが返したモデル")}>
        <h4>{t("Models returned by provider", "プロバイダーが返したモデル")}</h4>
        <p className="models-overview-note">{t("Choose a listed model to save it as your user-level default. The provider supplies IDs only, so capabilities such as image input are unknown.", "一覧のモデルを選ぶとユーザー既定モデルに保存します。プロバイダーからIDしか取得できないため、画像入力などの機能は不明です。")}</p>
        {settings?.configSources?.model && !["user", "default"].includes(settings.configSources.model) && <p role="status">{t("The active model is overridden by ", "現在のモデルは")}{configSourceLabel(settings.configSources.model, language)}{t(". A user default can be saved, but it will not affect this workspace until that override is removed.", "により上書きされています。ユーザー既定値は保存できますが、この上書きを解除するまでこの作業環境には反映されません。")}</p>}
        <ul>{liveModelIDs.map((id) => {
          const known = models.find((item) => item.id === id);
          const model = known || { id, name: id, group: safeProviderHost(settings?.baseURL || ""), free: false, vision: false };
          const isEffectiveDefault = settings?.model === id;
          const isSavedUserDefault = settings?.userConfig?.model === id;
          return <li key={id}><span title={id}>{model.name}<small>{known ? `${model.group}${model.vision ? ` · ${t("Vision", "画像対応")}` : ""}` : `${model.group} · ${t("Capabilities unknown", "機能未確認")}`}</small></span><button type="button" disabled={modelSettingsReloadRequired || !settings?.canEditUserConfig || !settings.etag || !!(settings.configSources?.model && !["user", "default"].includes(settings.configSources.model)) || savingModelID === id || !!savingModelID || isEffectiveDefault || isSavedUserDefault} onClick={() => void selectLiveModel(id)}>{savingModelID === id ? t("Saving…", "保存中…") : isEffectiveDefault ? t("Current default", "現在の既定") : isSavedUserDefault ? t("Saved user default", "保存済みのユーザー既定") : t("Use as default", "既定にする")}</button></li>;
        })}</ul>
        {modelSaveError && <p role="alert">{modelSaveError}</p>}
        {modelSettingsReloadRequired && <button type="button" disabled={!!savingModelID} onClick={() => void reloadModelSettings()}>{t("Reload settings", "設定を再読み込み")}</button>}
        {modelSaveMessage && <p role="status">{modelSaveMessage}</p>}
      </section>}
      {checkedAt && <p className="models-overview-note">{t("Availability checked", "確認日時")} {checkedAt}. {t("This checks only whether the provider lists a model; it does not send a prompt.", "プロバイダーの一覧を確認するのみで、プロンプトは送信しません。")}</p>}
      {models.length > 0 && (
        <>
        <div className="models-overview-filters"><label>{t("Find a model", "モデルを検索")}<input type="search" value={modelQuery} onChange={(event) => setModelQuery(event.target.value)} placeholder={t("Name, model ID, or provider", "名前、モデルID、プロバイダー")} /></label><label>{t("Provider", "プロバイダー")}<select value={providerFilter} onChange={(event) => setProviderFilter(event.target.value)}><option value="all">{t("All providers", "すべてのプロバイダー")}</option>{providers.map((provider) => <option key={provider} value={provider}>{provider}</option>)}</select></label><span aria-live="polite">{t(`${visibleModels.length} of ${models.length} models`, `${models.length}件中${visibleModels.length}件`)}</span></div>
        <div className="models-overview-table-wrap">
          <table className="models-overview-table">
            <thead><tr><th scope="col">{t("Provider", "プロバイダー")}</th><th scope="col">{t("Model", "モデル")}</th><th scope="col">{t("Availability", "利用状況")}</th></tr></thead>
            <tbody>{visibleModels.map((model) => {
              const status = availableIDs === undefined ? t("Not checked", "未確認") : availableIDs.has(model.id) ? t("Available", "利用可能") : t("Not listed", "一覧にありません");
              return <tr key={model.id}><td data-label={t("Provider", "プロバイダー")}>{model.group}</td><td data-label={t("Model", "モデル")}><span className="models-overview-name" title={model.name}>{model.name}</span><small><span className="models-overview-id" title={model.id}>{model.id}</span>{model.free && <span>{t("Free tier", "無料枠")}</span>}{model.vision && <span>{t("Vision", "画像対応")}</span>}</small></td><td data-label={t("Availability", "利用状況")}>{status}</td></tr>;
            })}{!visibleModels.length && <tr><td className="models-overview-empty" colSpan={3}>{t("No models match these filters.", "条件に一致するモデルがありません。")}</td></tr>}</tbody>
          </table>
        </div>
        </>
      )}
      {!loading && !loadError && models.length === 0 && <p>{t("No models are available in the configured catalog.", "モデルが登録されていません。")}</p>}
    </section>
  );
}
