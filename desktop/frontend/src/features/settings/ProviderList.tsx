import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { useI18n } from "../../i18n";
import { CUSTOM_PROVIDER, safeProviderHost } from "./modelSettings";
import type { ProviderCheck, ProviderChoice, Settings } from "./modelSettings";

type Tone = "ok" | "error" | "warn" | "muted";

export type ProviderActions = {
  saveKey: (provider: ProviderChoice, key: string) => Promise<boolean>;
  removeKey: (provider: ProviderChoice) => Promise<boolean>;
  check: (id: string) => void;
  use: (provider: ProviderChoice) => void;
};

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
  const [open, setOpen] = useState(() => (settings.apiKeySet || inUse === CUSTOM_PROVIDER ? "" : inUse));
  // "Connect" disappears when pressed, so focus goes on to the key field.
  const [connecting, setConnecting] = useState("");
  const canEdit = !!settings.canEditUserConfig;

  function stateOf(id: string, keySaved: boolean): { text: string; tone: Tone } {
    const check = checks[id];
    if (check?.state === "checking") return { text: t("Checking…", "確認中…"), tone: "muted" };
    if (check?.state === "ok") return { text: t("Connected", "接続を確認済み"), tone: "ok" };
    if (check?.state === "rejected") return { text: t("Key rejected", "キーが拒否されました"), tone: "error" };
    if (check?.state === "failed") return { text: t("Check failed", "確認できません"), tone: "error" };
    if (keySaved) return { text: t("Key saved", "キー保存済み"), tone: "muted" };
    if (id === inUse && settings.apiKeySet) return { text: t("Key set on the server", "サーバー側でキー設定済み"), tone: "muted" };
    return id === inUse ? { text: t("No key", "キーなし"), tone: "warn" } : { text: t("Not connected", "未接続"), tone: "muted" };
  }

  function row(id: string, name: string, detail: string, keySaved: boolean, action: ReactNode, body: ReactNode) {
    const state = stateOf(id, keySaved);
    const expanded = open === id;
    const bodyID = `provider-body-${id}`;
    return <li key={id} className="pv-row" data-provider={id}>
      <div className="pv-head">
        <button type="button" className="pv-toggle" aria-expanded={expanded} aria-controls={expanded ? bodyID : undefined} onClick={() => { setConnecting(""); setOpen(expanded ? "" : id); }}>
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

  const rows = providers.map((provider) => {
    const connected = provider.keyConfigured || (provider.id === inUse && settings.apiKeySet);
    const othersConnected = providers.some((item) => item.id !== provider.id && item.keyConfigured);
    const action = !canEdit ? null : connected
      ? <button type="button" className="secondary" disabled={busy || useBlocked || !settings.etag} aria-label={t(`Use ${provider.name}`, `${provider.name} を使う`)} onClick={() => actions.use(provider)}>{t("Use", "使う")}</button>
      : open === provider.id ? null : <button type="button" className="secondary" aria-label={t(`Connect ${provider.name}`, `${provider.name} をつなぐ`)} onClick={() => { setConnecting(provider.id); setOpen(provider.id); }}>{t("Connect", "つなぐ")}</button>;
    return row(provider.id, provider.name, "", provider.keyConfigured, action,
      <ProviderBody focusOnOpen={connecting === provider.id} provider={provider} connected={connected} canEdit={canEdit} busy={busy} check={checks[provider.id]} inUse={provider.id === inUse} removalBlocked={provider.id === inUse && othersConnected} actions={actions} />);
  });
  if (inUse === CUSTOM_PROVIDER) {
    rows.unshift(row(CUSTOM_PROVIDER, t("Custom endpoint", "独自の接続先"), safeProviderHost(settings.baseURL), false, null, <>
      <p className="pv-note">{t("The address is set under Endpoint and limits. Its key comes from the server.", "接続先は「接続先と上限」で設定します。キーはサーバー側の設定を使います。")}</p>
      <div className="pv-actions"><button type="button" className="secondary" disabled={busy} onClick={() => actions.check(CUSTOM_PROVIDER)}>{t("Check", "確認")}</button></div>
      <CheckResult check={checks[CUSTOM_PROVIDER]} />
    </>));
  }
  return <ul className="pv-list">{rows}</ul>;
}

function CheckResult({ check }: { check?: ProviderCheck }) {
  const { t } = useI18n();
  if (!check || check.state === "checking") return null;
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
  const focusRef = useRef<HTMLElement | null>(null);
  const seen = useRef(false);
  const asking = !connected || replacing;
  // Saving or switching replaces the pressed control; hand focus to what took its place.
  useEffect(() => {
    if (busy) return;
    const lost = !document.activeElement || document.activeElement === document.body;
    if (seen.current ? lost : focusOnOpen) focusRef.current?.focus();
    seen.current = true;
  }, [asking, removing, busy]);
  const focusTarget = (node: HTMLElement | null) => { if (node) focusRef.current = node; };
  if (!canEdit) return <p className="pv-note" role="status">{t("Admin access is required to change provider keys.", "プロバイダーのキーを変えるには管理者権限が必要です。")}</p>;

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
    <CheckResult check={check} />
  </form>;

  return <>
    <div className="pv-actions">
      <button ref={removing && !removalBlocked ? undefined : focusTarget} type="button" className="secondary" disabled={busy} onClick={() => actions.check(provider.id)}>{t("Check", "確認")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => { setRemoving(false); setReplacing(true); }}>{provider.keyConfigured ? t("Replace key", "キーを変える") : t("Save a key here", "ここにキーを保存")}</button>
      {provider.keyConfigured && !removing && <button type="button" className="text-button pv-remove" disabled={busy} onClick={() => setRemoving(true)}>{t("Remove key", "キーを外す")}</button>}
    </div>
    {removing && (removalBlocked
      ? <p className="pv-result" role="status">{t("This provider is in use. Choose a default model from another provider first.", "使用中のため外せません。先に別のプロバイダーのモデルを既定にしてください。")}</p>
      : <div className="pv-confirm" role="group" aria-label={t(`Remove the ${provider.name} key`, `${provider.name} のキーを外す`)}>
        <p>{inUse ? t("Runs cannot start until another key is saved. The key cannot be restored.", "別のキーを保存するまで実行できなくなります。外したキーは元に戻せません。") : t("The key is deleted from this server and cannot be restored.", "このサーバーからキーを削除します。元に戻せません。")}</p>
        <div className="pv-actions">
          <button type="button" className="danger" disabled={busy} onClick={() => void actions.removeKey(provider).then(() => setRemoving(false))}>{t("Remove key", "キーを外す")}</button>
          <button ref={focusTarget} type="button" className="secondary" disabled={busy} onClick={() => setRemoving(false)}>{t("Cancel", "キャンセル")}</button>
        </div>
      </div>)}
    <CheckResult check={check} />
  </>;
}
