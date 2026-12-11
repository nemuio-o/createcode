import { useEffect, useState } from "react";
import { connect, type Connection } from "../../api";
import { useI18n } from "../../i18n";
import {
  canPromptInstall,
  disablePush,
  enablePush,
  installPlatform,
  isStandalone,
  logoutWeb,
  onInstallPromptChange,
  promptInstall,
  pushState,
  sendTestPush,
  type PushState,
} from "../app/pwa";

type Props = {
  connection: Connection;
  onConnected: (value: Connection) => void;
  onConnectionChanging: () => boolean;
  /** Reload after signing out (injected for tests). */
  reload?: () => void;
};

function reason(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

/**
 * Connection settings when the UI is served by `createcode serve --web`: the
 * server address is the page itself, so there is no URL field. A browser signs
 * in with the server token or a one-time pairing link, and can sign out.
 */
export function WebConnectionSettings({ connection, onConnected, onConnectionChanging, reload = () => window.location.reload() }: Props) {
  const { t } = useI18n();
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function signIn() {
    setBusy(true);
    setError("");
    try {
      if (!onConnectionChanging()) return;
      const value = await connect("", token);
      if (!value.connected) throw new Error(t("The token was not accepted. Check it and try again.", "トークンが受け付けられませんでした。確認してもう一度入力してください。"));
      setToken("");
      onConnected(value);
    } catch (failure) {
      setError(reason(failure));
    } finally {
      setBusy(false);
    }
  }

  async function signOut() {
    setBusy(true);
    setError("");
    try {
      if (!onConnectionChanging()) return;
      await logoutWeb();
      reload();
    } catch (failure) {
      setError(reason(failure));
      setBusy(false);
    }
  }

  const via = connection.via === "tailscale"
    ? t("Signed in through your tailnet device identity.", "tailnet の端末の本人確認でサインインしています。")
    : connection.via === "pairing"
      ? t("Signed in with a pairing link.", "ペアリングのリンクでサインインしています。")
      : t("Signed in with the server token.", "サーバーのトークンでサインインしています。");

  return <>
    <div className="settings-section">
      <h3>{t("This browser", "このブラウザー")}</h3>
      {connection.connected ? <>
        <p>{via} {t("The session ends after 12 idle hours, 7 days, or a server restart.", "12 時間操作がないとき・7 日後・サーバーの再起動でセッションは終わります。")}</p>
        {error && <p className="field-error" role="alert">{error}</p>}
        <div className="settings-inline-actions">
          <button type="button" className="secondary" disabled={busy} onClick={() => void signOut()}>{busy ? t("Signing out…", "サインアウト中…") : t("Sign out of this browser", "このブラウザーからサインアウト")}</button>
        </div>
      </> : <form onSubmit={(event) => { event.preventDefault(); void signIn(); }}>
        <p>{t("Pair this device: on the computer running CreateCode, run createcode pair and scan the QR code, or open the link it prints. A link works once and expires after 5 minutes.", "この端末をペアリング：CreateCode を動かしているコンピューターで createcode pair を実行し、表示された QR コードを読み取るか、表示されたリンクを開きます。リンクは 1 回だけ、5 分以内に使えます。")}</p>
        <div className="settings-field">
          <label>
            {t("Access token", "アクセストークン")}
            <input type="password" autoComplete="off" aria-describedby="web-token-help" value={token} onChange={(event) => setToken(event.target.value)} placeholder={t("Server access token", "サーバーのアクセストークン")} />
          </label>
          <p className="settings-field-help" id="web-token-help">{t("Or sign in with the server token. It is sent once to start a browser session and is not stored in this browser.", "またはサーバーのトークンでサインインします。トークンはブラウザーのセッションを始めるために 1 回だけ送られ、このブラウザーには保存されません。")}</p>
        </div>
        {error && <p className="field-error" role="alert">{error}</p>}
        <div className="settings-inline-actions">
          <button className="primary" disabled={busy || !token.trim()}>{busy ? t("Signing in…", "サインイン中…") : t("Sign in", "サインイン")}</button>
        </div>
      </form>}
    </div>
    {connection.connected && <InstallGuide />}
    {connection.connected && <PushSettings />}
  </>;
}

function InstallGuide() {
  const { t } = useI18n();
  const [installed, setInstalled] = useState(() => isStandalone());
  const [canInstall, setCanInstall] = useState(() => canPromptInstall());
  useEffect(() => onInstallPromptChange(() => {
    setCanInstall(canPromptInstall());
    setInstalled(isStandalone());
  }), []);
  const platform = installPlatform();
  return <div className="settings-section">
    <h3>{t("Home Screen app", "ホーム画面のアプリ")}</h3>
    {installed ? <p>{t("CreateCode is running as an installed app on this device.", "CreateCode はこの端末にインストールしたアプリとして動いています。")}</p> : <>
      <p>{t("Add CreateCode to the Home Screen to open it full screen and to receive approval notifications.", "ホーム画面に追加すると全画面で開き、承認の通知を受け取れます。")}</p>
      {platform === "ios" ? <ol className="settings-steps">
        <li>{t("In Safari, tap the Share button.", "Safari で共有ボタンをタップします。")}</li>
        <li>{t("Choose Add to Home Screen, then Add.", "「ホーム画面に追加」を選び、「追加」をタップします。")}</li>
        <li>{t("Open CreateCode from the new Home Screen icon. Notifications need iOS 18.4 or later.", "ホーム画面の新しいアイコンから CreateCode を開きます。通知には iOS 18.4 以降が必要です。")}</li>
      </ol> : canInstall ? <div className="settings-inline-actions">
        <button type="button" className="secondary" onClick={() => void promptInstall()}>{t("Install app", "アプリをインストール")}</button>
      </div> : platform === "android" ? <ol className="settings-steps">
        <li>{t("In Chrome, open the menu.", "Chrome でメニューを開きます。")}</li>
        <li>{t("Choose Add to Home screen or Install app.", "「ホーム画面に追加」または「アプリをインストール」を選びます。")}</li>
      </ol> : <p>{t("Use the install button in the browser's address bar when it is offered.", "ブラウザーのアドレスバーにインストールのボタンが出ているときはそれを使います。")}</p>}
    </>}
  </div>;
}

function PushSettings() {
  const { t } = useI18n();
  const [state, setState] = useState<PushState | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    let alive = true;
    void pushState().then((value) => { if (alive) setState(value); }).catch(() => { if (alive) setState("unsupported"); });
    return () => { alive = false; };
  }, []);
  async function run(task: () => Promise<PushState | void>, done?: string) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const next = await task();
      if (next) setState(next);
      if (done) setMessage(done);
    } catch (failure) {
      setError(reason(failure));
    } finally {
      setBusy(false);
    }
  }
  const explanation: Record<PushState, string> = {
    unsupported: t("This browser cannot receive notifications from CreateCode.", "このブラウザーは CreateCode の通知を受け取れません。"),
    "needs-install": t("On iPhone and iPad, notifications work only in the Home Screen app. Add CreateCode to the Home Screen first.", "iPhone と iPad では、通知はホーム画面のアプリでだけ使えます。先にホーム画面に追加してください。"),
    insecure: t("Notifications need HTTPS. Open CreateCode through its tailnet address (https://…ts.net).", "通知には HTTPS が必要です。tailnet のアドレス（https://…ts.net）から開いてください。"),
    denied: t("Notifications are blocked for this site. Allow them in the browser or system settings, then return here.", "このサイトの通知はブロックされています。ブラウザーかシステムの設定で許可してから戻ってください。"),
    off: t("Get a notification on this device when a run is waiting for your approval.", "実行があなたの承認を待っているとき、この端末に通知を出せます。"),
    on: t("On: this device is notified when a run is waiting for your approval.", "オン：実行があなたの承認を待っているとき、この端末に通知が届きます。"),
  };
  return <div className="settings-section">
    <h3>{t("Approval notifications", "承認の通知")}</h3>
    {state === null ? <p>{t("Checking this device…", "この端末を確認中…")}</p> : <p>{explanation[state]}</p>}
    <p className="settings-field-help">{t("A notification names only the tool that is waiting. Commands, file paths, and arguments are never sent to the notification service.", "通知に含まれるのは承認を待つツールの名前だけです。コマンド・ファイルのパス・引数は通知サービスへ送りません。")}</p>
    {error && <p className="field-error" role="alert">{error}</p>}
    {message && <p role="status">{message}</p>}
    {(state === "off" || state === "on") && <div className="settings-inline-actions">
      {state === "off"
        ? <button type="button" className="primary" disabled={busy} onClick={() => void run(enablePush)}>{t("Turn on notifications", "通知をオンにする")}</button>
        : <>
          <button type="button" className="secondary" disabled={busy} onClick={() => void run(async () => { const sent = await sendTestPush(); setMessage(t(`Test sent to ${sent} ${sent === 1 ? "device" : "devices"}.`, `${sent} 台の端末へテストを送りました。`)); })}>{t("Send a test", "テストを送る")}</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => void run(disablePush)}>{t("Turn off on this device", "この端末ではオフにする")}</button>
        </>}
    </div>}
  </div>;
}
