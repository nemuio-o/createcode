import { useEffect, useRef, useState } from "react";
import { LogIn, LogOut } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";

export type MCPAuthFlow = { status: "pending" | "failed"; url?: string; error?: string };

export type MCPAuth = {
  signedIn: boolean;
  expired: boolean;
  expiresAt?: string;
  scopes: string[];
  flow?: MCPAuthFlow;
};

export type MCPSignInServer = { name: string; url?: string; auth?: MCPAuth };

export type MCPAuthStatus = {
  status: "pending" | "signed_in" | "failed" | "signed_out";
  url?: string;
  error?: string;
  expiresAt?: string;
};

export type MCPSignInApi = {
  start(name: string): Promise<{ status: "pending"; url: string }>;
  cancel(name: string): Promise<{ status: "signed_out" | "signed_in" }>;
  signOut(name: string): Promise<{ status: "signed_out" }>;
  status(name: string): Promise<MCPAuthStatus>;
};

export type MCPSignInProps = {
  server: MCPSignInServer;
  canManage: boolean;
  api?: MCPSignInApi;
  openURL?: (url: string) => void;
  onChanged?: () => void;
};

const defaultApi: MCPSignInApi = {
  start: (name) => json<{ status: "pending"; url: string }>("/mcp/auth", "POST", { name, action: "start" }),
  cancel: (name) => json<{ status: "signed_out" | "signed_in" }>("/mcp/auth", "POST", { name, action: "cancel" }),
  signOut: (name) => json<{ status: "signed_out" }>("/mcp/auth", "POST", { name, action: "signout" }),
  status: (name) => json<MCPAuthStatus>(`/mcp/auth?name=${encodeURIComponent(name)}`),
};

// The sign-in page must open in the user's own browser, where they are already
// signed in to the provider. The desktop app's runtime exposes Browser.OpenURL
// for that; the browser build falls back to a new tab.
const defaultOpenURL = (url: string) => {
  const runtime = (window as Window & { wails?: { Browser?: { OpenURL?: (target: string) => unknown } } }).wails;
  if (typeof runtime?.Browser?.OpenURL === "function") {
    void runtime.Browser.OpenURL(url);
    return;
  }
  window.open(url, "_blank", "noopener,noreferrer");
};

const POLL_INTERVAL_MS = 1500;
const POLL_TIMEOUT_MS = 5 * 60 * 1000;

type Phase =
  | { kind: "idle" }
  | { kind: "waiting"; url?: string }
  | { kind: "signed_in"; expiresAt?: string }
  | { kind: "signed_out" }
  | { kind: "timed_out" }
  | { kind: "failed"; error: string };

function initialPhase(auth: MCPAuth | undefined): Phase {
  if (auth?.flow?.status === "pending") return { kind: "waiting", url: auth.flow.url };
  if (auth?.flow?.status === "failed") return { kind: "failed", error: auth.flow.error || "" };
  return { kind: "idle" };
}

function errorStatus(reason: unknown) {
  return reason && typeof reason === "object" && typeof (reason as { status?: unknown }).status === "number"
    ? (reason as { status: number }).status
    : 0;
}

function errorMessage(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

// Sign-in errors arrive as the server's OAuth error text. Turn the common
// cases into plain words and keep the original detail for anything else.
function signInFailure(error: string, t: (en: string, ja: string) => string) {
  if (/access_denied/i.test(error)) return t("Access was declined on the sign-in page.", "サインインのページでアクセスが拒否されました。");
  if (/timed out/i.test(error)) return t("The sign-in page was not completed within 5 minutes.", "5分以内にサインインのページが完了しませんでした。");
  return error || t("unknown error", "不明なエラー");
}

function formatExpiry(value: string, language: string) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString(language === "ja" ? "ja-JP" : "en-US");
}

/**
 * Sign-in controls for a remote (HTTP) MCP server. The server keeps the OAuth
 * token; this component only starts the browser flow and polls for completion.
 */
export function MCPSignIn({ server, canManage, api = defaultApi, openURL = defaultOpenURL, onChanged }: MCPSignInProps) {
  const { t, language } = useI18n();
  const [phase, setPhase] = useState<Phase>(() => initialPhase(server.auth));
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [confirming, setConfirming] = useState(false);
  const onChangedRef = useRef(onChanged);
  onChangedRef.current = onChanged;

  useEffect(() => {
    if (!server.url || phase.kind !== "waiting") return;
    let alive = true;
    const deadline = Date.now() + POLL_TIMEOUT_MS;
    async function tick() {
      if (!alive) return;
      if (Date.now() >= deadline) {
        setPhase({ kind: "timed_out" });
        return;
      }
      try {
        const result = await api.status(server.name);
        if (!alive) return;
        if (result.status === "signed_in") {
          setPhase({ kind: "signed_in", expiresAt: result.expiresAt });
          onChangedRef.current?.();
        } else if (result.status === "failed") {
          setPhase({ kind: "failed", error: result.error || "" });
        } else if (result.status === "signed_out") {
          setPhase({ kind: "idle" });
        }
      } catch {
        /* Transient polling failures keep waiting until the timeout. */
      }
    }
    const timer = setInterval(tick, POLL_INTERVAL_MS);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, [api, phase.kind, server.name, server.url]);

  const signedIn = phase.kind === "signed_in" || (phase.kind === "idle" && server.auth?.signedIn === true);
  const expired = phase.kind === "idle" && server.auth?.expired === true;
  const expiresAt = phase.kind === "signed_in" ? phase.expiresAt : phase.kind === "idle" ? server.auth?.expiresAt : undefined;

  if (!server.url) return null;

  async function start() {
    if (busy || !canManage) return;
    setMessage("");
    setBusy(true);
    try {
      const result = await api.start(server.name);
      setPhase({ kind: "waiting", url: result.url });
      openURL(result.url);
    } catch (reason) {
      setMessage(errorStatus(reason) === 403
        ? t("Only the server owner can sign in to MCP servers.", "MCPサーバーにサインインできるのはサーバーの所有者だけです。")
        : t(`Could not start sign-in: ${errorMessage(reason)}`, `サインインを開始できませんでした：${errorMessage(reason)}`));
    } finally {
      setBusy(false);
    }
  }

  async function cancel() {
    if (busy) return;
    setMessage("");
    setBusy(true);
    try {
      const result = await api.cancel(server.name);
      if (result.status === "signed_in") {
        setPhase({ kind: "signed_in" });
        onChangedRef.current?.();
      } else {
        setPhase({ kind: "idle" });
      }
    } catch (reason) {
      setMessage(t(`Could not cancel sign-in: ${errorMessage(reason)}`, `サインインをキャンセルできませんでした：${errorMessage(reason)}`));
    } finally {
      setBusy(false);
    }
  }

  async function signOut() {
    if (busy) return;
    setMessage("");
    setBusy(true);
    try {
      await api.signOut(server.name);
      setPhase({ kind: "signed_out" });
      setConfirming(false);
      onChangedRef.current?.();
    } catch (reason) {
      setMessage(t(`Could not sign out: ${errorMessage(reason)}`, `サインアウトできませんでした：${errorMessage(reason)}`));
    } finally {
      setBusy(false);
    }
  }

  let statusText: string;
  let statusClass = "mcp-signin-status";
  if (phase.kind === "waiting") {
    statusText = t(
      "Finish signing in in your browser. This page updates when you are done.",
      "ブラウザでサインインを完了してください。完了するとこのページが更新されます。",
    );
  } else if (phase.kind === "timed_out") {
    statusText = t("Sign-in timed out. Try again.", "サインインがタイムアウトしました。もう一度お試しください。");
  } else if (phase.kind === "signed_in") {
    statusText = `${t("Signed in. New Runs can use ", "サインイン済みです。新しいRunで使用できます：")}${server.name}.`;
    if (expiresAt) statusText += ` · ${t("expires", "有効期限")} ${formatExpiry(expiresAt, language)}`;
    statusClass += " is-signed-in";
  } else if (expired) {
    statusText = t("Sign-in expired", "サインインの有効期限が切れています");
    statusClass += " is-warning";
  } else if (signedIn) {
    statusText = t("Signed in", "サインイン済み")
      + (expiresAt ? ` · ${t("expires", "有効期限")} ${formatExpiry(expiresAt, language)}` : "");
    statusClass += " is-signed-in";
  } else {
    statusText = t(
      "Not signed in. Only needed if this server asks for sign-in.",
      "サインインしていません。このサーバーがサインインを求める場合のみ必要です。",
    );
  }

  const ownerTitle = t("Only the server owner can sign in to MCP servers.", "MCPサーバーにサインインできるのはサーバーの所有者だけです。");
  const signInLabel = phase.kind === "failed" || phase.kind === "timed_out"
    ? t("Try again", "再試行")
    : signedIn || expired
      ? t("Sign in again", "再サインイン")
      : t("Sign in", "サインイン");

  return (
    <div className="mcp-signin">
      {phase.kind === "failed" ? (
        <p role="alert" className="mcp-signin-error">
          {t("Sign-in failed: ", "サインインに失敗しました：")}
          {signInFailure(phase.error, t)}
        </p>
      ) : (
        <p role="status" className={statusClass}>{statusText}</p>
      )}
      {message && <p role="alert" className="mcp-signin-error">{message}</p>}

      {confirming ? (
        <div className="mcp-signin-confirm">
          <p>
            {t(
              `Sign out of ${server.name}? Runs will not be able to use it until you sign in again.`,
              `${server.name}からサインアウトしますか？再度サインインするまでRunでは使用できません。`,
            )}
          </p>
          <div className="mcp-signin-actions">
            <button type="button" className="danger" disabled={busy} onClick={() => void signOut()}>
              <LogOut size={14} aria-hidden="true" />{busy ? t("Signing out…", "サインアウト中…") : t("Sign out", "サインアウト")}
            </button>
            <button type="button" disabled={busy} onClick={() => setConfirming(false)}>
              {t("Keep signed in", "サインインを維持")}
            </button>
          </div>
        </div>
      ) : phase.kind === "waiting" ? (
        <div className="mcp-signin-actions">
          <button type="button" disabled={busy} onClick={() => { if (phase.url) openURL(phase.url); }}>
            {t("Open the sign-in page again", "サインインページを再度開く")}
          </button>
          <button type="button" disabled={busy} onClick={() => void cancel()}>
            {t("Cancel", "キャンセル")}
          </button>
        </div>
      ) : (
        <div className="mcp-signin-actions">
          <button
            type="button"
            className={signedIn ? undefined : "primary"}
            disabled={busy || !canManage}
            title={!canManage ? ownerTitle : undefined}
            onClick={() => void start()}
          >
            <LogIn size={14} aria-hidden="true" />{busy ? t("Starting…", "開始中…") : signInLabel}
          </button>
          {(signedIn || expired) && (
            <button
              type="button"
              disabled={busy || !canManage}
              title={!canManage ? ownerTitle : undefined}
              onClick={() => setConfirming(true)}
            >
              <LogOut size={14} aria-hidden="true" />{t("Sign out", "サインアウト")}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
