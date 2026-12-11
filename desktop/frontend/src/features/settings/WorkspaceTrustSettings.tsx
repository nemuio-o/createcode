import { useCallback, useEffect, useState } from "react";
import { ShieldAlert, ShieldCheck } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";

export type WorkspaceTrustState = {
  root: string;
  trusted: boolean;
  restricted: boolean;
  source: string;
  inherited: boolean;
  error: string;
  ignored: string[];
};

export function workspaceTrustState(value: unknown): WorkspaceTrustState {
  const v = (value && typeof value === "object" ? value : {}) as Record<string, unknown>;
  const text = (key: string) => (typeof v[key] === "string" ? (v[key] as string) : "");
  const trusted = v.trusted === true;
  return {
    root: text("root"),
    trusted,
    // Anything unexpected is shown as restricted: the server fails closed too.
    restricted: !trusted,
    source: text("source"),
    inherited: v.inherited === true,
    error: text("error"),
    ignored: Array.isArray(v.ignored) ? v.ignored.filter((item): item is string => typeof item === "string") : [],
  };
}

type Scope = "workspace" | "parent";

/**
 * Workspace Trust (VS Code model). An untrusted folder runs in Restricted
 * Mode: the repository's own .createcode/permissions allow rules and
 * .createcode/hooks.json are ignored until the person trusts it here. Trusting
 * the parent folder covers every project inside it.
 */
export function WorkspaceTrustSettings({ cwd }: { cwd: string }) {
  const { t } = useI18n();
  const [state, setState] = useState<WorkspaceTrustState | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [saving, setSaving] = useState<"" | Scope | "revoke">("");
  const [saveError, setSaveError] = useState("");

  const load = useCallback(async () => {
    // Never show the previous project's decision while this one loads.
    setState(null);
    setSaveError("");
    if (!cwd) return;
    setLoading(true);
    setLoadError("");
    try {
      setState(workspaceTrustState(await json<unknown>(`/workspace/trust?cwd=${encodeURIComponent(cwd)}`)));
    } catch (reason) {
      setLoadError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setLoading(false);
    }
  }, [cwd]);

  useEffect(() => { void load(); }, [load]);

  async function update(trusted: boolean, scope: Scope, pending: "" | Scope | "revoke") {
    if (saving) return;
    setSaving(pending);
    setSaveError("");
    try {
      setState(workspaceTrustState(await json<unknown>(`/workspace/trust?cwd=${encodeURIComponent(cwd)}`, "PUT", { trusted, scope })));
    } catch (reason) {
      setSaveError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setSaving("");
    }
  }

  return (
    <section className="settings-phase4" aria-label={t("Workspace trust", "作業場所の信頼")}>
      <h3>{t("Workspace trust", "作業場所の信頼")}</h3>
      <p className="phase4-note">
        {t(
          "A folder you have not trusted runs in Restricted Mode: its .createcode/permissions cannot approve tools in advance and its .createcode/hooks.json does not run. Deny rules still apply.",
          "信頼していないフォルダは制限モードで動きます。.createcode/permissions による事前承認と .createcode/hooks.json は使われません。拒否の設定はそのまま有効です。",
        )}
      </p>
      {!cwd && <p className="phase4-status">{t("Open a conversation or project to check its trust.", "信頼の状態を見るには会話かプロジェクトを開いてください。")}</p>}
      {cwd && loading && !state && <p className="phase4-status" role="status">{t("Checking trust…", "信頼の状態を確認中…")}</p>}
      {cwd && loadError && (
        <div role="alert" className="field-error">
          <p>{t("Could not check workspace trust.", "作業場所の信頼を確認できませんでした。")} {loadError}</p>
          <button type="button" className="secondary" onClick={() => void load()}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}
      {cwd && state && (
        <>
          <p className="phase4-status trust-state" role="status" data-trusted={state.trusted ? "true" : "false"}>
            {state.trusted ? <ShieldCheck size={14} aria-hidden="true" /> : <ShieldAlert size={14} aria-hidden="true" />}
            <span>
              <strong>{state.trusted ? t("Trusted", "信頼済み") : t("Restricted Mode", "制限モード")}</strong>{" "}
              {trustDetail(state, t)}
            </span>
          </p>
          {state.restricted && state.ignored.length > 0 && (
            <p className="phase4-status">
              {t("Ignored until trusted:", "信頼するまで無視しているもの:")} {state.ignored.join(", ")}
            </p>
          )}
          <div className="phase4-list-actions">
            {state.restricted ? (
              <>
                <button type="button" className="is-primary" disabled={!!saving} onClick={() => void update(true, "workspace", "workspace")}>
                  {saving === "workspace" ? t("Trusting…", "信頼しています…") : t("Trust this folder", "このフォルダを信頼")}
                </button>
                <button type="button" disabled={!!saving} onClick={() => void update(true, "parent", "parent")}>
                  {saving === "parent" ? t("Trusting…", "信頼しています…") : t("Trust the parent folder", "親フォルダを信頼")}
                </button>
              </>
            ) : (
              <button type="button" disabled={!!saving} onClick={() => void update(false, "workspace", "revoke")}>
                {saving === "revoke" ? t("Restricting…", "制限しています…") : t("Restrict this folder", "このフォルダを制限")}
              </button>
            )}
          </div>
          {saveError && <p className="field-error" role="alert">{saveError}</p>}
        </>
      )}
    </section>
  );
}

type Translate = (english: string, japanese: string) => string;

function trustDetail(state: WorkspaceTrustState, t: Translate) {
  if (state.error) return t(`The trust list could not be read (${state.error}).`, `信頼の一覧を読めませんでした（${state.error}）。`);
  if (state.trusted && state.inherited) return t(`Inherited from ${state.source}.`, `${state.source} から引き継いでいます。`);
  if (state.trusted) return t("This folder is trusted.", "このフォルダは信頼されています。");
  if (state.source) return t(`Marked as not trusted at ${state.source}.`, `${state.source} で信頼しないと設定されています。`);
  return t("This folder has not been trusted yet.", "このフォルダはまだ信頼されていません。");
}
