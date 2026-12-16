import { useEffect, useRef, useState } from "react";
import { ChevronRight } from "lucide-react";
import { APIError, json, request } from "../../api";
import { useI18n } from "../../i18n";
import { DefaultModelPicker } from "./DefaultModelPicker";
import type { ModelGroup } from "./DefaultModelPicker";
import { ProviderList } from "./ProviderList";
import { RuntimeSettingsEditor } from "./RuntimeSettingsEditor";
import { CUSTOM_PROVIDER, configOverrideAction, configSourceLabel, isOverridden, parseModels, plainModelID, parseProviders, parseSettings, providerError, readProviderCheck, readSettings, safeProviderHost, sameEndpoint } from "./modelSettings";
import type { CustomProviderInput, ModelEntry, ProviderCheck, ProviderChoice, Settings } from "./modelSettings";

const errorText = (error: unknown) => (error instanceof Error ? error.message : String(error));

export function ModelsOverview({ onModelSelected, onProvidersChanged, activeConversationModel }: {
  onModelSelected?: (model: ModelEntry) => void;
  /** The set of connected providers or their models changed, so model lists elsewhere are out of date. */
  onProvidersChanged?: () => void;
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

  const modelFor = (id: string, provider: string, group: string): ModelEntry => {
    const known = models.find((item) => plainModelID(item.id) === id && (!item.provider || item.provider === provider));
    const result = checks[provider];
    const listed = result?.state === "ok" ? result.models.find((item) => item.id === id) : undefined;
    return { id, name: known?.name ?? listed?.name ?? id, group, free: known?.free ?? listed?.free ?? false, vision: known?.vision ?? listed?.vision ?? false, contextWindow: listed?.contextWindow ?? known?.contextWindow };
  };
  const isConnected = (item: ProviderChoice) => item.connected ?? (item.keyConfigured || (item.id === inUse && !!settings?.apiKeySet));

  /** Models a provider offers: its own list once loaded, otherwise the ones CreateCode knows. */
  function modelsOf(id: string, name: string): ModelEntry[] {
    const result = checks[id];
    const provider = providers.find((item) => item.id === id);
    const known = models.filter((item) => item.provider === id).map((item) => plainModelID(item.id));
    const ids = result?.state === "ok" ? [...new Set(result.ids)] : known.length ? known : provider?.model ? [provider.model] : [];
    if (id === inUse && settings?.model && !ids.includes(settings.model)) ids.unshift(settings.model);
    return ids.map((model) => modelFor(model, id, name));
  }

  const groups: ModelGroup[] = !settings ? [] : [
    ...(inUse === CUSTOM_PROVIDER && settings.baseURL ? [{ id: CUSTOM_PROVIDER, name: safeProviderHost(settings.baseURL) }] : []),
    ...providers.filter(isConnected),
  ].sort((a, b) => Number(b.id === inUse) - Number(a.id === inUse))
    .map(({ id, name }) => ({ id, name, blocked: !canChoose || modelFixed || (id !== inUse && endpointFixed), models: modelsOf(id, name) }));

  async function check(id: string): Promise<ProviderCheck> {
    setChecks((current) => ({ ...current, [id]: { state: "checking" } }));
    let result: ProviderCheck;
    try {
      result = readProviderCheck(await json<unknown>(id === CUSTOM_PROVIDER ? "/models/refresh" : `/providers/${encodeURIComponent(id)}/check`, "POST"), language);
    } catch (error) {
      result = { state: "failed", message: providerError(error, language) };
    }
    setChecks((current) => ({ ...current, [id]: result }));
    if (result.state === "ok") onProvidersChanged?.();
    return result;
  }

  async function reload(): Promise<Settings | undefined> {
    try {
      const [latest, list] = await Promise.all([readSettings(), json<unknown>("/providers", "GET").then(parseProviders)]);
      setSettings(latest);
      setProviders(list);
      setReloadRequired(false);
      onProvidersChanged?.();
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

  /** The first provider that works also becomes the default, so one step is enough to start. */
  async function startWith(provider: ProviderChoice, latest: Settings, hadProvider: boolean) {
    const result = await check(provider.id);
    if (hadProvider || modelFixed || endpointFixed || !latest.etag || result.state === "rejected") return;
    if (!provider.model) {
      setNotice({ text: t(`${provider.name} is saved. Choose a default model to start.`, `${provider.name} を保存しました。既定のモデルを選ぶと使えます。`), failed: false });
      setChoosing(true);
      return;
    }
    if (result.state === "ok" && !result.ids.includes(provider.model)) {
      setNotice({ text: t(`${provider.name} is connected, but ${provider.modelName} is not offered to this account. Choose a default model.`, `${provider.name} に接続しましたが、このアカウントでは ${provider.modelName} を使えません。既定のモデルを選んでください。`), failed: false });
      setChoosing(true);
      return;
    }
    await makeDefault(provider.id, modelFor(provider.model, provider.id, provider.name), latest);
  }

  async function saveKey(provider: ProviderChoice, apiKey: string): Promise<boolean> {
    let saved = false;
    const hadProvider = usable;
    await run(async () => {
      const latest = await changeKey(provider, "PUT", { apiKey });
      if (!latest) return;
      saved = true;
      await startWith(provider, latest, hadProvider);
    });
    return saved;
  }

  /** Adds a provider by address, or changes one that was added that way. Returns its id, or an error to show in the form. */
  async function saveCustom(input: CustomProviderInput, id?: string): Promise<{ id: string } | { error: string }> {
    let outcome: { id: string } | { error: string } = { error: "" };
    const hadProvider = usable;
    setNotice(undefined);
    await run(async () => {
      let saved: ProviderChoice;
      try {
        saved = await json<ProviderChoice>(id ? `/providers/${encodeURIComponent(id)}` : "/providers", id ? "PUT" : "POST", input);
      } catch (error) {
        if (!(error instanceof APIError) || error.reachable === false) await reload();
        outcome = { error: errorText(error) };
        return;
      }
      outcome = { id: saved.id };
      setChecks(({ [saved.id]: _old, ...rest }) => rest);
      const latest = await reload();
      if (latest) await startWith(saved, latest, hadProvider);
    });
    return outcome;
  }

  async function removeCustom(provider: ProviderChoice): Promise<boolean> {
    let removed = false;
    setNotice(undefined);
    await run(async () => {
      try {
        await request(`/providers/${encodeURIComponent(provider.id)}`, "DELETE");
        removed = true;
      } catch (error) { setNotice({ text: errorText(error), failed: true }); }
      setChecks(({ [provider.id]: _old, ...rest }) => rest);
      await reload();
    });
    return removed;
  }

  function switchTo(provider: ProviderChoice) {
    const result = checks[provider.id];
    if (!provider.model || (result?.state === "ok" && !result.ids.includes(provider.model))) {
      setChoosing(true);
      if (!result || result.state === "failed") void check(provider.id);
    }
    else if (settings) void run(() => makeDefault(provider.id, modelFor(provider.model, provider.id, provider.name), settings));
  }

  const currentProvider = preset?.name ?? (settings?.baseURL ? safeProviderHost(settings.baseURL) : "");
  const usable = !!settings && (settings.apiKeySet || inUse === CUSTOM_PROVIDER || settings.keyNeeded === false);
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
            {usable ? <dl className="pv-default-facts">
              <div><dt>{t("Provider", "プロバイダー")}</dt><dd>{currentProvider || "—"}</dd></div>
              <div><dt>{t("Model", "モデル")}</dt><dd>{settings.model ? modelFor(settings.model, inUse, "").name : t("Not set", "未設定")}</dd></div>
            </dl> : <p className="pv-default-empty">{groups.length ? t("Choose a model from a connected provider.", "つないだプロバイダーのモデルを選んでください。") : t("Not set. Connect a provider first.", "未設定です。先にプロバイダーをつないでください。")}</p>}
            {(usable || groups.length > 0) && <button ref={changeRef} type="button" className="secondary" aria-expanded={choosing} aria-describedby="default-model-heading" onClick={() => (choosing ? closePicker() : setChoosing(true))}>{choosing ? t("Close", "閉じる") : usable ? t("Change", "変える") : t("Choose", "選ぶ")}</button>}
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

        <ProviderList settings={settings} providers={providers} inUse={inUse} checks={checks} busy={busy || reloadRequired} useBlocked={modelFixed || endpointFixed} actions={{
          saveKey,
          removeKey: async (provider) => { let done = false; await run(async () => { done = !!(await changeKey(provider, "DELETE")); }); return done; },
          check: (id) => { if (checks[id]?.state !== "checking") void check(id); },
          use: switchTo,
          saveCustom,
          removeCustom,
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
