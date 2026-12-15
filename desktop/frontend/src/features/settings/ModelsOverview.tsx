import { useEffect, useRef, useState } from "react";
import { ChevronRight } from "lucide-react";
import { APIError, json, request } from "../../api";
import { useI18n } from "../../i18n";
import { DefaultModelPicker } from "./DefaultModelPicker";
import type { ModelGroup } from "./DefaultModelPicker";
import { ProviderList } from "./ProviderList";
import { RuntimeSettingsEditor } from "./RuntimeSettingsEditor";
import { CUSTOM_PROVIDER, configOverrideAction, configSourceLabel, isOverridden, parseModels, parseProviders, parseSettings, providerError, readSettings, safeProviderHost, sameEndpoint } from "./modelSettings";
import type { ModelEntry, ProviderCheck, ProviderChoice, Settings } from "./modelSettings";

const errorText = (error: unknown) => (error instanceof Error ? error.message : String(error));

export function ModelsOverview({ onModelSelected, activeConversationModel }: {
  onModelSelected?: (model: ModelEntry) => void;
  activeConversationModel?: { model: string; source: string };
}) {
  const { t, language } = useI18n();
  const [models, setModels] = useState<ModelEntry[]>([]);
  const [providers, setProviders] = useState<ProviderChoice[]>([]);
  const [settings, setSettings] = useState<Settings>();
  const [checks, setChecks] = useState<Record<string, ProviderCheck>>({});
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [busy, setBusy] = useState(false);
  const [choosing, setChoosing] = useState(false);
  const [notice, setNotice] = useState<{ text: string; failed: boolean }>();
  const [reloadRequired, setReloadRequired] = useState(false);
  const changeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    const controller = new AbortController();
    let current = true;
    void Promise.allSettled([
      json<unknown>("/models", "GET", undefined, undefined, controller.signal).then(parseModels),
      json<unknown>("/providers", "GET", undefined, undefined, controller.signal).then(parseProviders),
      readSettings(controller.signal),
    ]).then(([catalog, presets, loaded]) => {
      if (!current) return;
      if (catalog.status === "fulfilled") setModels(catalog.value);
      if (presets.status === "fulfilled") setProviders(presets.value);
      if (loaded.status === "fulfilled") setSettings(loaded.value);
      setLoadError([catalog, presets, loaded].flatMap((result) => (result.status === "rejected" ? [errorText(result.reason)] : [])).join(" "));
      setLoading(false);
    });
    return () => { current = false; controller.abort(); };
  }, []);

  // "Use" disappears once its provider is in use; keep the keyboard on the page.
  const wasBusy = useRef(false);
  useEffect(() => {
    if (wasBusy.current && !busy && (!document.activeElement || document.activeElement === document.body)) changeRef.current?.focus();
    wasBusy.current = busy;
  }, [busy]);

  const preset = settings && providers.find((item) => sameEndpoint(item.baseURL, settings.baseURL));
  const inUse = preset?.id ?? CUSTOM_PROVIDER;
  const modelFixed = isOverridden(settings?.configSources?.model);
  const endpointFixed = isOverridden(settings?.configSources?.baseURL);
  const canChoose = !!settings?.canEditUserConfig && !!settings.etag && !reloadRequired;

  const modelFor = (id: string, group: string): ModelEntry => models.find((item) => item.id === id) ?? { id, name: id, group, free: false, vision: false };

  /** Models a provider offers: its own list once loaded, otherwise the ones CreateCode knows. */
  function modelsOf(id: string, name: string): ModelEntry[] {
    const result = checks[id];
    const direct = providers.filter((item) => item.id !== "commandcode").map((item) => item.model);
    const provider = providers.find((item) => item.id === id);
    const ids = result?.state === "ok" ? [...new Set(result.ids)]
      : id === "commandcode" ? models.map((model) => model.id).filter((model) => !direct.includes(model))
        : provider ? [provider.model] : [];
    if (id === inUse && settings?.model && !ids.includes(settings.model)) ids.unshift(settings.model);
    return ids.map((model) => modelFor(model, name));
  }

  const groups: ModelGroup[] = !settings ? [] : [
    ...(inUse === CUSTOM_PROVIDER && settings.baseURL ? [{ id: CUSTOM_PROVIDER, name: safeProviderHost(settings.baseURL) }] : []),
    ...providers.filter((item) => item.keyConfigured || (item.id === inUse && settings.apiKeySet)),
  ].sort((a, b) => Number(b.id === inUse) - Number(a.id === inUse))
    .map(({ id, name }) => ({ id, name, blocked: !canChoose || modelFixed || (id !== inUse && endpointFixed), models: modelsOf(id, name) }));

  async function check(id: string): Promise<ProviderCheck> {
    setChecks((current) => ({ ...current, [id]: { state: "checking" } }));
    let result: ProviderCheck;
    try {
      const response = await json<{ ids: unknown }>(id === CUSTOM_PROVIDER ? "/models/refresh" : `/providers/${encodeURIComponent(id)}/check`, "POST");
      if (!Array.isArray(response?.ids) || response.ids.some((item) => typeof item !== "string")) throw new Error("The provider returned an invalid model list.");
      result = { state: "ok", ids: response.ids as string[], at: new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) };
    } catch (error) {
      result = { state: /endpoint returned 40[13]/.test(errorText(error)) ? "rejected" : "failed", message: providerError(error, language) };
    }
    setChecks((current) => ({ ...current, [id]: result }));
    return result;
  }

  async function reload(): Promise<Settings | undefined> {
    try {
      const [latest, list] = await Promise.all([readSettings(), json<unknown>("/providers", "GET").then(parseProviders)]);
      setSettings(latest);
      setProviders(list);
      setReloadRequired(false);
      return latest;
    } catch {
      setReloadRequired(true);
      setNotice({ text: t("The result is unknown and settings could not be reloaded. Reload before trying again.", "結果を確認できず、設定も再読み込みできませんでした。再試行の前に再読み込みしてください。"), failed: true });
      return undefined;
    }
  }

  async function makeDefault(target: string, model: ModelEntry, from: Settings): Promise<void> {
    const provider = providers.find((item) => item.id === target);
    const moves = !!provider && !sameEndpoint(provider.baseURL, from.baseURL);
    setNotice(undefined);
    try {
      setSettings(parseSettings(await request("/settings", "PUT", moves ? { baseURL: provider.baseURL, model: model.id } : { model: model.id }, { "If-Match": from.etag ?? "" })));
    } catch {
      // The write is never repeated: read back what the server holds and say which it is.
      const latest = await reload();
      if (!latest) return;
      if (latest.model !== model.id || (moves && !sameEndpoint(provider.baseURL, latest.baseURL))) {
        setNotice({ text: t("The default model was not changed. The settings were reloaded; try again.", "既定のモデルは変わっていません。設定を読み直したので、もう一度お試しください。"), failed: true });
        return;
      }
    }
    onModelSelected?.(model);
    setNotice({ text: t(`Default model is now ${model.name}.`, `既定のモデルを ${model.name} にしました。`), failed: false });
  }

  async function run(work: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    try { await work(); } finally { setBusy(false); }
  }

  function closePicker() {
    setChoosing(false);
    changeRef.current?.focus();
  }

  async function changeKey(provider: ProviderChoice, method: "PUT" | "DELETE", body?: { apiKey: string }): Promise<Settings | undefined> {
    setNotice(undefined);
    try {
      await request(`/providers/${encodeURIComponent(provider.id)}/key`, method, body);
    } catch (error) {
      if (error instanceof APIError && error.reachable !== false) setNotice({ text: errorText(error), failed: true });
      else if (await reload()) setNotice({ text: t("The result is unknown. The list was reloaded; check it before trying again.", "結果を確認できませんでした。一覧を読み直したので、状態を見てから再試行してください。"), failed: true });
      return undefined;
    }
    setChecks(({ [provider.id]: _old, ...rest }) => rest);
    return reload();
  }

  async function saveKey(provider: ProviderChoice, apiKey: string): Promise<boolean> {
    let saved = false;
    const hadKey = !!settings?.apiKeySet;
    await run(async () => {
      const latest = await changeKey(provider, "PUT", { apiKey });
      if (!latest) return;
      saved = true;
      const result = await check(provider.id);
      // The first working key also becomes the default, so one step is enough to start.
      if (hadKey || modelFixed || endpointFixed || !latest.etag || result.state === "rejected") return;
      if (result.state === "ok" && !result.ids.includes(provider.model)) {
        setNotice({ text: t(`${provider.name} is connected, but ${provider.modelName} is not offered to this account. Choose a default model.`, `${provider.name} に接続しましたが、このアカウントでは ${provider.modelName} を使えません。既定のモデルを選んでください。`), failed: false });
        setChoosing(true);
        return;
      }
      await makeDefault(provider.id, modelFor(provider.model, provider.name), latest);
    });
    return saved;
  }

  function switchTo(provider: ProviderChoice) {
    const result = checks[provider.id];
    if (result?.state === "ok" && !result.ids.includes(provider.model)) setChoosing(true);
    else if (settings) void run(() => makeDefault(provider.id, modelFor(provider.model, provider.name), settings));
  }

  const currentProvider = preset?.name ?? (settings?.baseURL ? safeProviderHost(settings.baseURL) : "");
  const fixed = ([["model", settings?.configSources?.model], ["endpoint", settings?.configSources?.baseURL]] as const).filter(([, source]) => isOverridden(source));
  const conversationSources: Record<string, string> = {
    config: t("folder or user settings", "フォルダーまたはユーザー設定"),
    agent: t("the selected Agent", "選択中のAgent"),
    session: t("chosen for that conversation", "会話ごとの選択"),
    flag: t("server start option", "サーバーの起動オプション"),
    env: t("server environment variable", "サーバーの環境変数"),
  };
  const conversation = activeConversationModel && activeConversationModel.model !== settings?.model
    ? { model: activeConversationModel.model, source: conversationSources[activeConversationModel.source] || activeConversationModel.source } : undefined;

  return (
    <section className="models-overview" aria-label={t("Models and providers", "モデルとプロバイダー")}>
      {loading && <p role="status">{t("Loading settings…", "設定を読み込み中…")}</p>}
      {loadError && <p role="alert">{t("Could not load all model settings.", "モデル設定の一部を読み込めませんでした。")} {loadError}</p>}
      {settings && <>
        <h4 id="default-model-heading">{t("Default model", "既定のモデル")}</h4>
        <div className="pv-default">
          <div className="pv-default-row">
            <span className="pv-default-name">{settings.model ? modelFor(settings.model, "").name : t("Not set", "未設定")}{currentProvider && <small>{currentProvider}</small>}</span>
            <button ref={changeRef} type="button" className="secondary" aria-expanded={choosing} aria-describedby="default-model-heading" onClick={() => (choosing ? closePicker() : setChoosing(true))}>{choosing ? t("Close", "閉じる") : t("Change", "変える")}</button>
          </div>
          {conversation && <p className="pv-note">{t("The open conversation uses ", "開いている会話のモデル: ")}<code>{conversation.model}</code>{t(` (${conversation.source}).`, `（${conversation.source}）`)}</p>}
          {fixed.length > 0 && <div className="pv-fixed" role="status">
            <p>{t("Set outside this screen, so it cannot be changed here:", "この画面の外で決まっているため、ここでは変えられません:")}</p>
            <ul>{fixed.map(([field, source]) => <li key={field}>{field === "model" ? t("Model", "モデル") : t("Endpoint", "接続先")} ({configSourceLabel(source, language)}): {configOverrideAction(field, source, language)}</li>)}</ul>
          </div>}
          {choosing && <DefaultModelPicker groups={groups} currentGroup={inUse} currentModel={settings.model} checks={checks} busy={busy} onLoad={(id) => void check(id)} onClose={closePicker}
            onPick={(target, model) => void run(async () => { await makeDefault(target, model, settings); closePicker(); })} />}
        </div>
        {notice && <p className="pv-result" role={notice.failed ? "alert" : "status"}>{notice.text}</p>}
        {reloadRequired && <button type="button" className="secondary" disabled={busy} onClick={() => void run(async () => { if (await reload()) setNotice({ text: t("Settings reloaded.", "設定を再読み込みしました。"), failed: false }); })}>{t("Reload settings", "設定を再読み込み")}</button>}

        <h4>{t("Providers", "プロバイダー")}</h4>
        <ProviderList settings={settings} providers={providers} inUse={inUse} checks={checks} busy={busy || reloadRequired} useBlocked={modelFixed || endpointFixed} actions={{
          saveKey,
          removeKey: async (provider) => { let done = false; await run(async () => { done = !!(await changeKey(provider, "DELETE")); }); return done; },
          check: (id) => { if (checks[id]?.state !== "checking") void check(id); },
          use: switchTo,
        }} />

        <details className="pv-advanced settings-disclosure">
          <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t("Endpoint and limits", "接続先と上限")}</summary>
          <RuntimeSettingsEditor settings={settings} onSaved={setSettings} />
          <p className="pv-note">{t("Environment, project, and profile settings take precedence over these values. A response that starts below the token threshold may still exceed it. If a model fails, no other model is tried automatically.", "環境変数・プロジェクト・プロファイルの設定はこの値より優先されます。しきい値未満で始まった応答が、しきい値を超えることがあります。モデルが失敗しても、別のモデルを自動では試しません。")}</p>
        </details>
      </>}
    </section>
  );
}
