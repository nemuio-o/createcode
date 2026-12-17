import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { ChevronRight, Plus } from "lucide-react";
import { useI18n } from "../../i18n";
import { CUSTOM_PROVIDER, safeProviderHost } from "./modelSettings";
import type { CustomProviderInput, ProviderCheck, ProviderChoice, Settings } from "./modelSettings";

type Tone = "error" | "warn" | "muted";

export type ProviderActions = {
  saveKey: (provider: ProviderChoice, key: string) => Promise<boolean>;
  removeKey: (provider: ProviderChoice) => Promise<boolean>;
  check: (id: string) => void;
  use: (provider: ProviderChoice) => void;
  /** Adds a provider by address, or changes one added that way. */
  saveCustom: (input: CustomProviderInput, id?: string) => Promise<{ id: string } | { error: string }>;
  removeCustom: (provider: ProviderChoice) => Promise<boolean>;
};

/** Servers people run themselves, at the address each one uses by default. */
const LOCAL_SERVERS = [
  { name: "Ollama", baseURL: "http://localhost:11434/v1" },
  { name: "LM Studio", baseURL: "http://localhost:1234/v1" },
  { name: "llama.cpp", baseURL: "http://localhost:8080/v1" },
  { name: "vLLM", baseURL: "http://localhost:8000/v1" },
];

export function ProviderList({ settings, providers, inUse, checks, busy, useBlocked, actions }: {
  settings: Settings;
  providers: ProviderChoice[];
  /** Provider id, or CUSTOM_PROVIDER. */
  inUse: string;
  checks: Record<string, ProviderCheck>;
  busy: boolean;
  /** The endpoint or model is fixed outside the user settings, so "Use" would do nothing. */
  useBlocked: boolean;
  actions: ProviderActions;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState("");
  // Picked in the list of providers to add, but without a key yet.
  const [connecting, setConnecting] = useState("");
  const [adding, setAdding] = useState(false);
  /** The form for a provider that is not in the catalog, with what is known about it already. */
  const [draft, setDraft] = useState<{ name: string; baseURL: string }>();
  const canEdit = !!settings.canEditUserConfig;
  const isConnected = (provider: ProviderChoice) => provider.connected ?? (provider.keyConfigured || (provider.id === inUse && settings.apiKeySet));
  const anyConnected = inUse === CUSTOM_PROVIDER || providers.some(isConnected);
  // Only what the user connected is listed; the rest waits behind "Add provider".
  // The built-in default is in effect before anyone chose it; without a key it is not "in use".
  const chosen = !!settings.configSources?.baseURL && settings.configSources.baseURL !== "default";
  const listed = providers.filter((provider) => isConnected(provider) || provider.id === connecting || (provider.id === inUse && anyConnected && chosen));
  const catalogOpen = canEdit && !connecting && !draft && (adding || !anyConnected);

  function stateOf(id: string, keySaved: boolean, custom = false): { text: string; tone: Tone } {
    const check = checks[id];
    if (check?.state === "checking") return { text: t("Checking…", "確認中…"), tone: "muted" };
    if (check?.state === "ok" && (check.keyVerified || !keySaved)) return { text: t("Connected", "接続を確認済み"), tone: "muted" };
    if (check?.state === "rejected") return { text: t("Key rejected", "キーが拒否されました"), tone: "error" };
    if (check?.state === "failed") return { text: t("Check failed", "確認できません"), tone: "error" };
    if (custom && !keySaved) return { text: t("Not checked", "未確認"), tone: "muted" };
    if (keySaved) return { text: t("Key saved", "キー保存済み"), tone: "muted" };
    if (id === inUse && settings.apiKeySet) return { text: t("Key set on the server", "サーバー側でキー設定済み"), tone: "muted" };
    return id === inUse ? { text: t("No key", "キーなし"), tone: "warn" } : { text: t("Not connected", "未接続"), tone: "muted" };
  }

  function row(id: string, name: string, detail: string, keySaved: boolean, action: ReactNode, body: ReactNode, custom = false) {
    const state = stateOf(id, keySaved, custom);
    const expanded = open === id;
    const bodyID = `provider-body-${id}`;
    return <li key={id} className="pv-row" data-provider={id}>
      <div className="pv-head">
        <button type="button" className="pv-toggle" aria-expanded={expanded} aria-controls={expanded ? bodyID : undefined} onClick={() => { if (id !== connecting) setConnecting(""); setOpen(expanded ? "" : id); }}>
          <ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />
          <span className="pv-text">
            <span className="pv-name">{name}{detail && <small>{detail}</small>}</span>
            <span className="pv-state" data-tone={state.tone}>{state.text}</span>
          </span>
        </button>
        {id === inUse ? <span className="pv-in-use">{t("In use", "使用中")}</span> : action}
      </div>
      {expanded && <div className="pv-body" id={bodyID}>{body}</div>}
    </li>;
  }

  const rows = listed.map((provider) => {
    const connected = isConnected(provider);
    const othersConnected = providers.some((item) => item.id !== provider.id && (item.connected ?? item.keyConfigured));
    const action = !canEdit ? null : connected
      ? <button type="button" className="secondary" disabled={busy || useBlocked || !settings.etag} aria-label={t(`Use ${provider.name}`, `${provider.name} を使う`)} onClick={() => actions.use(provider)}>{t("Use", "使う")}</button>
      : <button type="button" className="secondary" disabled={busy} onClick={() => { setConnecting(""); setOpen(""); setAdding(true); }}>{t("Cancel", "キャンセル")}</button>;
    return row(provider.id, provider.name, provider.custom ? safeProviderHost(provider.baseURL) : "", provider.keyConfigured, action,
      <ProviderBody focusOnOpen={connecting === provider.id} provider={provider} connected={connected} canEdit={canEdit} busy={busy} check={checks[provider.id]} inUse={provider.id === inUse} removalBlocked={provider.id === inUse && othersConnected} actions={{
        ...actions,
        saveKey: async (target, key) => {
          const saved = await actions.saveKey(target, key);
          if (saved) { setConnecting(""); setAdding(false); }
          return saved;
        },
        removeKey: async (target) => {
          const removed = await actions.removeKey(target);
          if (removed && !target.custom) setOpen("");
          return removed;
        },
      }} />, provider.custom);
  });
  if (inUse === CUSTOM_PROVIDER) {
    rows.unshift(row(CUSTOM_PROVIDER, t("Custom endpoint", "独自の接続先"), safeProviderHost(settings.baseURL), false, null, <>
      <p className="pv-note">{t("The address is set under Endpoint and limits. Its key comes from the server.", "接続先は「接続先と上限」で設定します。キーはサーバー側の設定を使います。")}</p>
      <div className="pv-actions">
        <button type="button" className="secondary" disabled={busy} onClick={() => actions.check(CUSTOM_PROVIDER)}>{t("Check", "確認")}</button>
        {canEdit && <button type="button" className="secondary" disabled={busy} onClick={() => setDraft({ name: "", baseURL: /redacted/i.test(settings.baseURL) ? "" : settings.baseURL })}>{t("Give it a name and its own key", "名前と専用のキーを付ける")}</button>}
      </div>
      <CheckResult check={checks[CUSTOM_PROVIDER]} />
    </>));
  }
  return <>
    <div className="pv-section-head">
      <h4>{t("Providers", "プロバイダー")}</h4>
      {canEdit && anyConnected && !connecting && !draft && <button type="button" className="secondary" aria-expanded={adding} onClick={() => setAdding(!adding)}>{adding ? t("Close", "閉じる") : <><Plus size={14} aria-hidden="true" />{t("Add provider", "プロバイダーを追加")}</>}</button>}
    </div>
    {!canEdit && !anyConnected && <p className="pv-note" role="status">{t("Admin access is required to change provider keys.", "プロバイダーのキーを変えるには管理者権限が必要です。")}</p>}
    {catalogOpen && <ProviderCatalog providers={providers.filter((provider) => !isConnected(provider))} focusOnOpen={adding} onOther={(known) => { setAdding(false); setDraft(known); }}
      onPick={(id) => { setAdding(false); setConnecting(id); setOpen(id); }} />}
    {draft && <div className="pv-catalog" role="group" aria-label={t("Connect a provider by its API URL", "APIのURLでプロバイダーをつなぐ")}>
      <h5>{draft.baseURL ? draft.name : t("Connect a provider by its API URL", "APIのURLでプロバイダーをつなぐ")}</h5>
      <CustomProviderForm initial={{ ...draft, protocol: "openai" }} busy={busy} onCancel={() => { setDraft(undefined); setAdding(true); }}
        onSave={async (input) => {
          const result = await actions.saveCustom(input);
          if ("error" in result) return result.error;
          setDraft(undefined);
          setOpen(result.id);
          return "";
        }} />
    </div>}
    {rows.length > 0 && <ul className="pv-list">{rows}</ul>}
  </>;
}

/** Every provider that is not connected yet, searchable by name. */
function ProviderCatalog({ providers, focusOnOpen, onPick, onOther }: {
  providers: ProviderChoice[];
  focusOnOpen: boolean;
  onPick: (id: string) => void;
  onOther: (known: { name: string; baseURL: string }) => void;
}) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  useEffect(() => { if (focusOnOpen) searchRef.current?.focus(); }, []);
  const wanted = query.trim().toLocaleLowerCase();
  const shown = providers.filter((provider) => !wanted || `${provider.name} ${provider.id}`.toLocaleLowerCase().includes(wanted));
  const local = LOCAL_SERVERS.filter((server) => !wanted || server.name.toLocaleLowerCase().includes(wanted));
  return <div className="pv-catalog" role="group" aria-label={t("Add a provider", "追加するプロバイダー")}>
      <input ref={searchRef} type="search" aria-label={t("Find a provider", "プロバイダーを検索")} placeholder={t("Find a provider", "プロバイダーを検索")} value={query} onChange={(event) => setQuery(event.currentTarget.value)} />
    <div className="pv-catalog-list">
      <button type="button" className="pv-other" data-add="other" onClick={() => onOther({ name: query.trim(), baseURL: "" })}>
        <span>{t("Not in the list", "一覧にないプロバイダー")}<small>{t("Connect with its API URL (OpenAI- or Anthropic-compatible)", "APIのURLを入力してつなぐ（OpenAI互換・Anthropic互換）")}</small></span>
        <ChevronRight size={14} aria-hidden="true" />
      </button>
      {shown.length > 0 && <section aria-label={t("Services", "サービス")}>
        <h5>{t("Services", "サービス")}</h5>
        <ul>{shown.map((provider) => <li key={provider.id}><button type="button" data-add={provider.id} onClick={() => onPick(provider.id)}>{provider.name}</button></li>)}</ul>
      </section>}
      {local.length > 0 && <section aria-label={t("Run on your own machine", "自分のマシンで動かすもの")}>
        <h5>{t("Run on your own machine", "自分のマシンで動かすもの")}</h5>
        <ul>{local.map((server) => <li key={server.name}><button type="button" data-add={server.name} onClick={() => onOther(server)}>{server.name}</button></li>)}</ul>
      </section>}
      {!shown.length && !local.length && <p className="pv-note" role="status">{t("No provider matches. Connect it with its API URL above.", "該当するプロバイダーがありません。上からAPIのURLでつなげます。")}</p>}
    </div>
  </div>;
}

/** Any service that speaks one of the two common formats, at any address. */
function CustomProviderForm({ initial, editing = false, busy, onSave, onCancel }: {
  initial: CustomProviderInput;
  editing?: boolean;
  busy: boolean;
  /** Resolves to an error to show, or "" when it was saved. */
  onSave: (input: CustomProviderInput) => Promise<string>;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [name, setName] = useState(initial.name);
  const [baseURL, setBaseURL] = useState(initial.baseURL);
  const [protocol, setProtocol] = useState(initial.protocol);
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const nameRef = useRef<HTMLInputElement>(null);
  const addressRef = useRef<HTMLInputElement>(null);
  useEffect(() => { (initial.name && !initial.baseURL ? addressRef : nameRef).current?.focus(); }, []);
  const moved = editing && safeProviderHost(baseURL) !== safeProviderHost(initial.baseURL);
  return <form className="pv-form" onSubmit={(event) => {
    event.preventDefault();
    if (busy || !name.trim() || !baseURL.trim()) return;
    setError("");
    void onSave({ name: name.trim(), baseURL: baseURL.trim(), protocol, ...(key.trim() ? { apiKey: key.trim() } : {}) }).then((problem) => { if (problem) setError(problem); });
  }}>
    <label className="pv-field">{t("Name", "名前")}
      <input ref={nameRef} aria-label={t("Provider name", "プロバイダーの名前")} maxLength={60} autoComplete="off" value={name} disabled={busy} onChange={(event) => setName(event.currentTarget.value)} />
    </label>
    <label className="pv-field">{t("API URL", "APIのURL")}
      <input ref={addressRef} type="url" aria-label={t("Provider API URL", "プロバイダーのAPIのURL")} autoComplete="off" spellCheck={false} placeholder="https://api.example.com/v1" value={baseURL} disabled={busy} onChange={(event) => setBaseURL(event.currentTarget.value)} />
    </label>
    <fieldset className="pv-format">
      <legend>{t("API format", "APIの形式")}</legend>
      {([["openai", t("OpenAI-compatible", "OpenAI互換")], ["anthropic", t("Anthropic-compatible", "Anthropic互換")]] as const).map(([value, label]) =>
        <label key={value}><input type="radio" name="provider-format" value={value} checked={protocol === value} disabled={busy} onChange={() => setProtocol(value)} />{label}</label>)}
    </fieldset>
    {!editing && <label className="pv-field">{t("API key (leave empty if none is needed)", "APIキー（不要なら空のまま）")}
      <input type="password" aria-label={t("Provider API key", "プロバイダーのAPIキー")} autoComplete="new-password" spellCheck={false} value={key} disabled={busy} onChange={(event) => setKey(event.currentTarget.value)} />
    </label>}
    {moved && <p className="pv-note">{t("The saved key belongs to the old URL and will be removed.", "保存済みのキーは前のURL用なので、保存すると外れます。")}</p>}
    {!editing && <p className="pv-note">{t("\"localhost\" means the computer CreateCode's server runs on. The key is stored on that server only and sent only to this URL.", "localhost は、CreateCode のサーバーが動いているマシンを指します。キーはそのサーバーにだけ保存し、このURLにだけ送ります。")}</p>}
    {error && <p className="pv-result" role="alert">{error}</p>}
    <div className="pv-actions">
      <button type="submit" className="primary" disabled={busy || !name.trim() || !baseURL.trim()}>{busy ? t("Saving…", "保存中…") : t("Save and check", "保存して確認")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t("Cancel", "キャンセル")}</button>
    </div>
  </form>;
}

function CheckResult({ check, keySaved = false }: { check?: ProviderCheck; keySaved?: boolean }) {
  const { t } = useI18n();
  if (!check || check.state === "checking") return null;
  if (check.state === "ok" && keySaved && !check.keyVerified) return <p className="pv-result" role="status">{t(`Models listed: ${check.ids.length}. This provider lists them to anyone, so the key is only proven by the first message.`, `モデル ${check.ids.length} 件を取得しました。一覧は誰にでも返るため、キーが正しいかは最初の送信で分かります。`)}</p>;
  if (check.state === "ok") return <p className="pv-result" role="status">{t(`Models listed: ${check.ids.length}, checked at ${check.at}. No prompt was sent.`, `モデル ${check.ids.length} 件を取得（${check.at}）。プロンプトは送っていません。`)}</p>;
  return <p className="pv-result" role="alert">{check.message}</p>;
}

function ProviderBody({ focusOnOpen, provider, connected, canEdit, busy, check, inUse, removalBlocked, actions }: {
  focusOnOpen: boolean;
  provider: ProviderChoice;
  connected: boolean;
  canEdit: boolean;
  busy: boolean;
  check?: ProviderCheck;
  inUse: boolean;
  removalBlocked: boolean;
  actions: ProviderActions;
}) {
  const { t } = useI18n();
  const [key, setKey] = useState("");
  const [replacing, setReplacing] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [editing, setEditing] = useState(false);
  const focusRef = useRef<HTMLElement | null>(null);
  const seen = useRef(false);
  const asking = !connected || replacing;
  const custom = !!provider.custom;
  // Saving or switching replaces the pressed control; hand focus to what took its place.
  useEffect(() => {
    if (busy) return;
    const lost = !document.activeElement || document.activeElement === document.body;
    if (seen.current ? lost : focusOnOpen) focusRef.current?.focus();
    seen.current = true;
  }, [asking, removing, editing, busy]);
  const focusTarget = (node: HTMLElement | null) => { if (node) focusRef.current = node; };
  if (!canEdit) return <p className="pv-note" role="status">{t("Admin access is required to change provider keys.", "プロバイダーのキーを変えるには管理者権限が必要です。")}</p>;

  if (editing) return <CustomProviderForm editing initial={{ name: provider.name, baseURL: provider.baseURL, protocol: provider.protocol === "anthropic" ? "anthropic" : "openai" }} busy={busy} onCancel={() => setEditing(false)}
    onSave={async (input) => {
      const result = await actions.saveCustom(input, provider.id);
      if ("error" in result) return result.error;
      setEditing(false);
      return "";
    }} />;

  if (asking) return <form className="pv-form" onSubmit={(event) => {
    event.preventDefault();
    const value = key.trim();
    if (!value || busy) return;
    setKey("");
    void actions.saveKey(provider, value).then((saved) => { if (saved) setReplacing(false); });
  }}>
    <label className="pv-field">{t("API key", "APIキー")}
      <input ref={focusTarget} type="password" aria-label={t(`${provider.name} API key`, `${provider.name} の APIキー`)} autoComplete="new-password" spellCheck={false} value={key} disabled={busy} placeholder={t("Paste the key", "キーを貼り付け")} onChange={(event) => setKey(event.currentTarget.value)} />
    </label>
    <div className="pv-actions">
      <button type="submit" className="primary" disabled={busy || !key.trim()}>{busy ? t("Saving…", "保存中…") : t("Save and check", "保存して確認")}</button>
      {replacing && <button type="button" className="secondary" disabled={busy} onClick={() => { setKey(""); setReplacing(false); }}>{t("Cancel", "キャンセル")}</button>}
      {provider.keyURL && <a href={provider.keyURL} target="_blank" rel="noreferrer">{t(`Get a key from ${provider.name}`, `${provider.name} でキーを取得`)}</a>}
    </div>
    <p className="pv-note">{t("Stored on this server only.", "キーはこのサーバーにだけ保存します。")}</p>
    <CheckResult check={check} keySaved={provider.keyConfigured} />
  </form>;

  const removeLabel = custom ? t("Remove provider", "プロバイダーを削除") : t("Remove key", "キーを外す");
  return <>
    <div className="pv-actions">
      <button ref={removing && !removalBlocked ? undefined : focusTarget} type="button" className="secondary" disabled={busy} onClick={() => actions.check(provider.id)}>{t("Check", "確認")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => { setRemoving(false); setReplacing(true); }}>{provider.keyConfigured ? t("Replace key", "キーを変える") : custom ? t("Add a key", "キーを追加") : t("Save a key here", "ここにキーを保存")}</button>
      {custom && <button type="button" className="secondary" disabled={busy} onClick={() => { setRemoving(false); setEditing(true); }}>{t("Edit", "編集")}</button>}
      {(provider.keyConfigured || custom) && !removing && <button type="button" className="text-button pv-remove" disabled={busy} onClick={() => setRemoving(true)}>{removeLabel}</button>}
    </div>
    {removing && (removalBlocked
      ? <p className="pv-result" role="status">{t("This provider is in use. Choose a default model from another provider first.", "使用中のため外せません。先に別のプロバイダーのモデルを既定にしてください。")}</p>
      : <div className="pv-confirm" role="group" aria-label={custom ? t(`Remove ${provider.name}`, `${provider.name} を削除`) : t(`Remove the ${provider.name} key`, `${provider.name} のキーを外す`)}>
        <p>{custom ? t("The URL and its key are deleted from this server. Threads that use its models need another model.", "URLとキーをこのサーバーから削除します。このモデルを使うスレッドは、別のモデルを選ぶ必要があります。") : inUse ? t("Runs cannot start until another key is saved. The key cannot be restored.", "別のキーを保存するまで実行できなくなります。外したキーは元に戻せません。") : t("The key is deleted from this server and cannot be restored.", "このサーバーからキーを削除します。元に戻せません。")}</p>
        <div className="pv-actions">
          <button type="button" className="danger" disabled={busy} onClick={() => void (custom ? actions.removeCustom(provider) : actions.removeKey(provider)).then(() => setRemoving(false))}>{removeLabel}</button>
          <button ref={focusTarget} type="button" className="secondary" disabled={busy} onClick={() => setRemoving(false)}>{t("Cancel", "キャンセル")}</button>
        </div>
      </div>)}
    <CheckResult check={check} keySaved={provider.keyConfigured} />
  </>;
}
