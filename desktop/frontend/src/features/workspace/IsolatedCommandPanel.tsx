import { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { APIError, json, query } from "../../api";
import { useI18n } from "../../i18n";

type Availability = {
  available: boolean;
  adminScope?: boolean;
  managedDir?: string;
  platform?: string;
  networkAccess?: boolean;
  appContainerNeeded?: boolean;
};
type IsolatedCommand = {
  sessionID: string;
  cwd: string;
  name: string;
  command: string;
  keep: boolean;
};
type IsolatedResult = {
  isError: boolean;
  output: string;
  stdout: string;
  stderr: string;
  exitCode: number;
  timedOut: boolean;
  appContainerEnforced: boolean;
  allowReadDirs: string[];
  worktree: string;
  isolationPath: string;
  created: boolean;
  cleaned: boolean;
};
type AttemptPhase = "sending" | "unknown" | "completed" | "blocked" | "rejected";
type Attempt = {
  key: string;
  createdAt: number;
  body: IsolatedCommand;
  phase: AttemptPhase;
  blockedReason?: "server-error" | "sandbox-unconfirmed" | "expired";
  result?: IsolatedResult;
  error?: string;
  status?: number;
};

const storageKey = (server: string, cwd: string, sessionID: string) =>
  `createcode.isolated-command:${encodeURIComponent(JSON.stringify([server, cwd, sessionID]))}`;

function readAttempt(key: string): Attempt | undefined | null {
  try {
    const raw = sessionStorage.getItem(key);
    if (!raw) return undefined;
    const value = JSON.parse(raw) as Attempt;
    if (!value?.key || !value.body?.command || !value.body?.cwd || !value.body?.sessionID || !Number.isFinite(value.createdAt)) return null;
    if (value.phase === "sending" || value.phase === "unknown") {
      const age = Date.now() - value.createdAt;
      // Server idempotency entries expire after 24 hours. Stop at 23 hours so
      // clock skew or expiry cleanup cannot turn a result check into a new run.
      if (!Number.isFinite(age) || age < 0 || age >= 23 * 60 * 60 * 1000) {
        return { ...value, phase: "blocked", blockedReason: "expired", error: "This request is too old to replay safely; the server may have expired its idempotency record. Inspect server state before starting another command." };
      }
    }
    // A WebView reload can interrupt the response after the server has run the
    // command. Resume only by replaying this exact key and request body.
    if (value.phase === "sending") return { ...value, phase: "unknown", error: "The previous request ended without a saved response." };
    return value;
  } catch {
    return null;
  }
}

function hasSessionStorage(): boolean {
  try {
    const key = "createcode.isolated-command:probe";
    sessionStorage.setItem(key, "1");
    sessionStorage.removeItem(key);
    return true;
  } catch {
    return false;
  }
}

function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

export default function IsolatedCommandPanel({ cwd, sessionID, server }: {
  cwd: string;
  sessionID: string;
  server: string;
}) {
  const { t } = useI18n();
  const key = storageKey(server, cwd, sessionID);
  const [availability, setAvailability] = useState<Availability>();
  const [availabilityState, setAvailabilityState] = useState<"loading" | "ready" | "error">("loading");
  const [availabilityError, setAvailabilityError] = useState("");
  const [refresh, setRefresh] = useState(0);
  const [loadedAttempt] = useState(() => readAttempt(key));
  const [attempt, setAttempt] = useState<Attempt | undefined>(() => loadedAttempt || undefined);
  const [storageCorrupt, setStorageCorrupt] = useState(loadedAttempt === null);
  const [command, setCommand] = useState(() => loadedAttempt == null ? "" : loadedAttempt.body.command);
  const [keep, setKeep] = useState(() => loadedAttempt == null ? false : loadedAttempt.body.keep);
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const [storageError, setStorageError] = useState("");
  const hasWorkspace = !!cwd.trim() && !!sessionID.trim();
  const canRun = availability?.available === true && availability.adminScope === true;
  const formLocked = storageCorrupt || (!!attempt && attempt.phase !== "rejected");

  useEffect(() => {
    if (!hasWorkspace) {
      setAvailability(undefined);
      setAvailabilityState("ready");
      setAvailabilityError("");
      return;
    }
    let active = true;
    setAvailability(undefined);
    setAvailabilityState("loading");
    setAvailabilityError("");
    void json<Availability>("/isolate" + query({ cwd, sessionID }))
      .then((value) => {
        if (!active) return;
        setAvailability(value);
        setAvailabilityState("ready");
      })
      .catch((error: unknown) => {
        if (!active) return;
        setAvailabilityError(messageOf(error));
        setAvailabilityState("error");
      });
    return () => { active = false; };
  }, [cwd, hasWorkspace, refresh, sessionID]);

  function persist(next: Attempt, requireSaved = true): boolean {
    try {
      sessionStorage.setItem(key, JSON.stringify(next));
      setStorageError("");
      setAttempt(next);
      return true;
    } catch {
      setStorageError(t("The request could not be saved in this tab, so no new command was sent.", "このタブに要求を保存できないため、新しいコマンドは送信していません。"));
      if (!requireSaved) setAttempt(next);
      return false;
    }
  }

  async function sendSameRequest(saved: Attempt) {
    if (busyRef.current) return;
    busyRef.current = true;
    const sending: Attempt = { ...saved, phase: "sending", error: "", status: undefined };
    if (!persist(sending)) {
      busyRef.current = false;
      return;
    }
    setBusy(true);
    try {
      const result = await json<IsolatedResult>("/isolate", "POST", sending.body, { "Idempotency-Key": sending.key });
      if (result.appContainerEnforced !== true) {
        persist({ ...sending, phase: "blocked", blockedReason: "sandbox-unconfirmed", result, error: t("The server did not confirm AppContainer enforcement. Do not run another command until this result is reviewed.", "サーバーがAppContainerによる隔離を確認できませんでした。結果を確認するまで、別のコマンドを実行しないでください。") }, false);
        return;
      }
      persist({ ...sending, phase: "completed", result, error: "" }, false);
    } catch (error) {
      const status = error instanceof APIError ? error.status : undefined;
      const inProgress = error instanceof APIError && status === 409 && error.payload?.title === "in progress";
      if (inProgress || (error instanceof APIError && error.reachable === false) || !(error instanceof APIError)) {
        persist({ ...sending, phase: "unknown", status, error: messageOf(error) }, false);
      } else if (status !== undefined && status >= 500) {
        // The server drops failed idempotency records for 5xx. Replaying could
        // run a command whose first result is uncertain, so the UI fails closed.
        persist({ ...sending, phase: "blocked", blockedReason: "server-error", status, error: messageOf(error) }, false);
      } else {
        persist({ ...sending, phase: "rejected", status, error: messageOf(error) }, false);
      }
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  function startNewRequest() {
    if (!canRun || storageCorrupt || !command.trim() || busyRef.current) return;
    if (!hasSessionStorage()) {
      setStorageError(t("This browser tab cannot safely save the request key. The command was not sent.", "このブラウザータブでは要求キーを安全に保存できません。コマンドは送信していません。"));
      return;
    }
    const idempotencyKey = crypto.randomUUID();
    const body: IsolatedCommand = {
      sessionID,
      cwd,
      name: `desktop-${idempotencyKey.replace(/-/g, "").slice(0, 12)}`,
      command,
      keep,
    };
    const next: Attempt = { key: idempotencyKey, createdAt: Date.now(), body, phase: "sending" };
    if (!persist(next)) return;
    void sendSameRequest(next);
  }

  function reset() {
    if (busyRef.current) return;
    try {
      sessionStorage.removeItem(key);
      setStorageError("");
    } catch {
      setStorageError(t("The previous request record could not be cleared. Reload before starting another command.", "前回の要求記録を消去できません。別のコマンドを始める前に再読み込みしてください。"));
      return;
    }
    setAttempt(undefined);
    setCommand("");
    setKeep(false);
  }

  return <section className="isolated-command" aria-labelledby="isolated-command-title">
    <header className="isolated-command-header">
      <div>
        <h3 id="isolated-command-title">{t("Strictly isolated command", "厳格に隔離してコマンドを実行")}</h3>
        <p>{t("Runs from the committed Git HEAD in a managed clone. Uncommitted changes are excluded; writes stay in the clone; network and extra read paths are disabled.", "Gitの確定済みHEADから管理対象の複製を作って実行します。未コミット変更は含まず、書き込みは複製内に限定され、ネットワークと追加読み取りパスは無効です。")}</p>
      </div>
      <button type="button" className="icon" aria-label={t("Refresh isolation availability", "隔離実行の利用可否を更新")} disabled={availabilityState === "loading"} onClick={() => setRefresh((value) => value + 1)}><RefreshCw size={13} /></button>
    </header>
    {!hasWorkspace ? <p role="status">{t("Open a session workspace before using isolated commands.", "隔離コマンドを使うにはセッションの作業場所を開いてください。")}</p>
      : availabilityState === "loading" ? <p role="status">{t("Checking strict isolation for this workspace…", "この作業場所の隔離実行を確認しています…")}</p>
        : availabilityState === "error" ? <p className="field-error" role="alert">{availabilityError}</p>
          : !availability?.available ? <p role="status">{t(`Strict isolation is unavailable for this workspace on ${availability?.platform || "the current server"}. No normal-privilege fallback is offered.`, `${availability?.platform || "現在のサーバー"}ではこの作業場所の厳格な隔離を利用できません。通常権限での代替実行はありません。`)}</p>
            : availability.adminScope !== true ? <p role="status">{t("The connected server token does not have the admin scope required to run isolated commands.", "接続中のサーバートークンに隔離コマンド実行に必要なadmin権限がありません。")}</p>
              : <>
                {availability.managedDir && <p className="isolated-command-path">{t("Managed clones:", "管理対象の複製先:")} <code>{availability.managedDir}</code></p>}
                {storageCorrupt && <p className="field-error" role="alert">{t("The saved request record is unreadable. A previous command may have run, so this workspace is locked against new isolated commands until its server state is reviewed.", "保存済み要求を読み取れません。前回のコマンドが実行済みかもしれないため、サーバー状態を確認するまでこの作業場所の新しい隔離コマンドを停止します。")}</p>}
                <label>
                  {t("Command", "コマンド")}
                  <textarea aria-label={t("Isolated command", "隔離コマンド")} value={command} disabled={formLocked || busy} maxLength={16000} spellCheck={false} onChange={(event) => setCommand(event.target.value)} placeholder={t("Enter a command to run in the isolated clone…", "隔離された複製内で実行するコマンドを入力…")} />
                </label>
                <label className="isolated-command-keep"><input type="checkbox" checked={keep} disabled={formLocked || busy} onChange={(event) => setKeep(event.target.checked)} />{t("Keep the clone after it finishes", "実行後も複製を残す")}</label>
                {storageError && <p className="field-error" role="alert">{storageError}</p>}
                {attempt?.error && <p className={attempt.phase === "blocked" ? "field-error" : "isolated-command-status"} role={attempt.phase === "blocked" ? "alert" : "status"}>
                  {attempt.phase === "unknown" ? t("Result not confirmed. Checking again reuses the same request body and idempotency key; no new key is generated automatically.", "結果を確認できていません。再確認では同じ要求本文と冪等性キーを使い、新しいキーを自動生成しません。") : attempt.phase === "blocked" ? attempt.blockedReason === "expired" ? t("The request is older than the server replay window. Do not start another command until the server state is reviewed.", "サーバー側の再生可能期間を過ぎています。サーバー状態を確認するまで別のコマンドを実行しないでください。") : attempt.blockedReason === "sandbox-unconfirmed" ? t("The server did not confirm AppContainer enforcement. Do not run another command until this result is reviewed.", "サーバーがAppContainerによる隔離を確認できませんでした。結果を確認するまで別のコマンドを実行しないでください。") : t("The server returned an unsafe-to-retry result. Do not submit this command again until the server state is reviewed.", "安全に再試行できない結果です。サーバー状態を確認するまで、このコマンドを再送しないでください。") : attempt.phase === "rejected" ? t("The server rejected this request before execution. Edit it and start a new attempt if appropriate.", "サーバーは実行前に要求を拒否しました。必要なら内容を修正して新しい試行を開始してください。") : t("The previous request is still being submitted.", "前回の要求を送信中です。")}
                  {attempt.status ? ` (${attempt.status})` : ""} {attempt.error}
                </p>}
                {attempt?.result && <div className="isolated-command-result" aria-label={t("Isolated command result", "隔離コマンドの結果")}>
                  <strong>{attempt.result.timedOut ? t("Timed out", "タイムアウト") : t(`Exit code ${attempt.result.exitCode}`, `終了コード ${attempt.result.exitCode}`)}</strong>
                  <p>{attempt.result.appContainerEnforced ? t("AppContainer enforced. Network access disabled.", "AppContainerによる隔離を確認しました。ネットワークアクセスは無効です。") : t("AppContainer enforcement was not confirmed. Treat this output as unverified.", "AppContainerによる隔離を確認できませんでした。この出力は未検証として扱ってください。")}</p>
                  <p>{t("Clone:", "複製:")} <code>{attempt.result.isolationPath || attempt.result.worktree}</code></p>
                  <p>{attempt.result.cleaned ? t("The new clone was cleaned up.", "新しく作成した複製を削除しました。") : attempt.body.keep ? t("The clone was kept as requested.", "指定どおり複製を残しました。") : t("An existing clone was preserved.", "既存の複製は保持しました。")}</p>
                  {attempt.result.allowReadDirs?.length > 0 ? <p>{t("Additional readable paths:", "追加で読み取り可能なパス:")} {attempt.result.allowReadDirs.join(", ")}</p> : <p>{t("No additional read paths were granted.", "追加の読み取りパスは許可していません。")}</p>}
                  {attempt.result.stdout && <><strong>{t("Standard output", "標準出力")}</strong><pre>{attempt.result.stdout}</pre></>}
                  {attempt.result.stderr && <><strong>{t("Standard error", "標準エラー")}</strong><pre>{attempt.result.stderr}</pre></>}
                </div>}
                <div className="isolated-command-actions">
                  {!storageCorrupt && (!attempt || attempt.phase === "rejected") ? <button type="button" className="primary" disabled={busy || !command.trim()} onClick={startNewRequest}>{busy ? t("Running in isolation…", "隔離環境で実行中…") : attempt ? t("Run as a new attempt", "新しい試行として実行") : t("Run in isolation", "隔離して実行")}</button>
                    : !storageCorrupt && attempt?.phase === "unknown" ? <button type="button" className="secondary" disabled={busy} onClick={() => void sendSameRequest(attempt)}>{busy ? t("Checking…", "確認中…") : t("Check this run", "この実行結果を確認")}</button>
                      : !storageCorrupt && attempt?.phase === "completed" ? <button type="button" className="secondary" disabled={busy} onClick={reset}>{t("New isolated command", "別の隔離コマンド")}</button>
                        : null}
                </div>
              </>}
  </section>;
}
