import { useI18n } from "../../i18n";
import { Fragment, useCallback, useEffect, useRef, useState } from "react";
import { APIError, isRunActive, items, request, restoreDatabaseBackup, verifyDatabaseBackup } from "../../api";
import type { Session } from "../../api";
import { ConfirmAction } from "./ConfirmAction";

type SessionManagementProps = {
  activeSessions: Session[];
  sessionsLoading?: boolean;
  runningSessionIds: ReadonlySet<string>;
  /** Threads that wait for a decision; they are not called running. */
  waitingSessionIds?: ReadonlySet<string>;
  admin?: boolean;
  onSessionsChanged: () => void | Promise<void>;
};

const maxBackupUploadBytes = 2 * 1024 * 1024 * 1024;

function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MiB`;
  return `${(bytes / 1024 / 1024 / 1024).toFixed(1)} GiB`;
}

export function SessionManagement({ activeSessions, sessionsLoading = false, runningSessionIds, waitingSessionIds, admin = true, onSessionsChanged }: SessionManagementProps) {
  const { t, language } = useI18n();
  const [archived, setArchived] = useState<Session[]>([]);
  const [trashed, setTrashed] = useState<Session[]>([]);
  const [loading, setLoading] = useState(true);
  const [busySession, setBusySession] = useState("");
  const [confirmingDelete, setConfirmingDelete] = useState("");
  const [confirmingEmptyTrash, setConfirmingEmptyTrash] = useState(false);
  const [confirmingTrash, setConfirmingTrash] = useState("");
  // Threads the server refused to remove because a run this app did not know about is active.
  const [foundRunning, setFoundRunning] = useState<ReadonlySet<string>>(new Set());
  const isRunning = (id: string) => runningSessionIds.has(id) || foundRunning.has(id);
  const trashRunning = foundRunning.has("trash") || trashed.some((session) => isRunning(session.id));
  const [loadError, setLoadError] = useState("");
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState("");
  const [backupFile, setBackupFile] = useState<File>();
  const backupInput = useRef<HTMLInputElement | null>(null);
  const [backupBusy, setBackupBusy] = useState(false);
  const [backupError, setBackupError] = useState("");
  const [backupVerification, setBackupVerification] = useState<{ name: string; bytes: number; sha256: string }>();
  const [backupDestination, setBackupDestination] = useState(() => `createcode-restored-${new Date().toISOString().replace(/[:.]/g, "-")}.db`);
  const [backupRestoreConfirmed, setBackupRestoreConfirmed] = useState(false);
  const [backupRestoreKey, setBackupRestoreKey] = useState("");
  const [backupRestoreResult, setBackupRestoreResult] = useState<{ restored: string; bytes: number; sha256: string }>();
  const backupVerified = Boolean(backupFile && backupVerification?.name === backupFile.name && backupVerification.bytes === backupFile.size);

  const reloadLists = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      const [archiveItems, trashItems] = await Promise.all([
        items<Session>("/sessions/archived"),
        items<Session>("/trash"),
      ]);
      setArchived(archiveItems);
      setTrashed(trashItems);
    } catch (error) {
      setLoadError(error instanceof Error ? error.message : String(error));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reloadLists();
  }, [reloadLists]);

  async function setSessionArchived(id: string, value: boolean) {
    const current = await request(`/sessions/${encodeURIComponent(id)}`);
    const etag = current.headers.ETag || current.headers.etag;
    if (!etag || etag === "*") throw new APIError("The server did not provide a safe session version. Refresh and try again.", 428);
    await request(`/sessions/${encodeURIComponent(id)}`, "PATCH", { archived: value }, { "If-Match": etag });
  }

  async function verifyBackup() {
    const selected = backupFile;
    if (!selected || backupBusy) return;
    setBackupBusy(true);
    setBackupError("");
    setBackupVerification(undefined);
    try {
      const result = await verifyDatabaseBackup(selected);
      setBackupVerification({ name: selected.name, ...result });
    } catch (error) {
      setBackupError(error instanceof Error ? error.message : String(error));
    } finally {
      setBackupBusy(false);
    }
  }

  async function restoreBackup() {
    const selected = backupFile;
    const destination = backupDestination.trim();
    if (!selected || !backupVerified || !destination || !backupRestoreConfirmed || backupBusy || backupRestoreResult) return;
    const key = backupRestoreKey || crypto.randomUUID();
    setBackupRestoreKey(key);
    setBackupBusy(true);
    setBackupError("");
    try {
      const result = await restoreDatabaseBackup(selected, destination, key);
      setBackupRestoreResult(result);
    } catch (error) {
      setBackupError(t(
        `Could not confirm the restore. Check the destination before retrying; retrying with the same file and destination reuses the same operation key. ${error instanceof Error ? error.message : String(error)}`,
        `復元結果を確認できませんでした。再試行前に保存先を確認してください。同じファイルと保存先なら同じ操作キーで結果を照会します。 ${error instanceof Error ? error.message : String(error)}`,
      ));
    } finally {
      setBackupBusy(false);
    }
  }

  async function perform(id: string, label: string, operation: () => Promise<unknown>, askAgain?: () => void) {
    if (busySession) return;
    setBusySession(id);
    setActionError("");
    setNotice("");
    let confirmed = false;
    try {
      await operation();
      confirmed = true;
      setFoundRunning((value) => { const next = new Set(value); next.delete(id); return next; });
    } catch (error) {
      if (askAgain && isRunActive(error) && !isRunning(id) && !(id === "trash" && trashRunning)) {
        setFoundRunning((value) => new Set(value).add(id));
        askAgain();
      } else if (isRunActive(error)) setActionError(t("The run did not stop, so nothing was deleted. Try again in a moment.", "実行が止まらなかったため、削除していません。少し待ってからもう一度試してください。"));
      else setActionError(t(`Could not confirm ${label.toLowerCase()}. The lists will be refreshed before you decide whether to try again. ${error instanceof Error ? error.message : String(error)}`, `操作結果を確認できませんでした。一覧を更新します。再試行する前に結果を確認してください。 ${error instanceof Error ? error.message : String(error)}`));
    } finally {
      try {
        await reloadLists();
        await onSessionsChanged();
        if (confirmed) setNotice(t(`${label} completed.`, label === "Archive" ? "アーカイブしました。" : label === "Move to trash" ? "ゴミ箱へ移しました。" : label === "Delete permanently" ? "完全に削除しました。" : label === "Empty trash" ? "ゴミ箱を空にしました。" : "復元しました。"));
      } catch (error) {
        setActionError(t(`Could not refresh thread data. ${error instanceof Error ? error.message : String(error)}`, `スレッド情報を更新できませんでした。 ${error instanceof Error ? error.message : String(error)}`));
      } finally {
        setBusySession("");
      }
    }
  }

  const stopQuery = (id: string) => isRunning(id) ? "?stopRunning=true" : "";
  function moveToTrash(id: string) {
    setConfirmingTrash("");
    void perform(id, "Move to trash", () => request(`/sessions/${encodeURIComponent(id)}/trash${stopQuery(id)}`, "POST"), () => setConfirmingTrash(id));
  }
  function deletePermanently(id: string) {
    setConfirmingDelete("");
    void perform(id, "Delete permanently", () => request(`/sessions/${encodeURIComponent(id)}${stopQuery(id)}`, "DELETE"), () => setConfirmingDelete(id));
  }
  function emptyTrash() {
    setConfirmingEmptyTrash(false);
    void perform("trash", "Empty trash", () => request("/trash/purge", "POST", { confirm: true, ...(trashRunning ? { stopRunning: true } : {}) }), () => setConfirmingEmptyTrash(true));
  }
  const trashButton = (session: Session) => <button type="button" disabled={Boolean(busySession)} onClick={() => isRunning(session.id) ? setConfirmingTrash(session.id) : moveToTrash(session.id)}>{t("Move to trash", "ゴミ箱へ移す")}</button>;
  const trashQuestion = (session: Session) => confirmingTrash === session.id && <ConfirmAction
    message={t("This thread is running. Stop the run and move the thread to the trash?", "このスレッドは実行中です。実行を止めて、ゴミ箱へ移しますか？")}
    confirmLabel={t("Stop and move to trash", "止めてゴミ箱へ移す")}
    busy={Boolean(busySession)}
    onConfirm={() => moveToTrash(session.id)}
    onCancel={() => setConfirmingTrash("")}
  />;

  return (
    <section className="session-management" aria-label={t("Thread management", "スレッド管理")}>
      <h3>{t("Organize threads", "スレッドの整理")}</h3>
      <p>{t("Archive threads to keep them out of the main list. Move threads to the trash for soft deletion. Restoring keeps their conversation data.", "アーカイブすると一覧から隠せます。ゴミ箱からの復元時には会話も戻ります。")}</p>
      {loadError && <div role="alert" className="session-management-load-error"><p>{t("Could not load archive and trash lists.", "アーカイブとゴミ箱を読み込めませんでした。")} {loadError}</p><button type="button" disabled={loading} onClick={() => void reloadLists()}>{t("Retry loading", "再読み込み")}</button></div>}
      {actionError && <p role="alert" className="field-error">{actionError}</p>}
      {notice && <p role="status" className="session-management-notice">{notice}</p>}

      <section className="session-management-group" aria-labelledby="database-backup-title">
        <h4 id="database-backup-title">{t("Full database backup", "データベース全体のバックアップ")}</h4>
        <p>{t("Downloads a verified SQLite snapshot from the connected server. Workspace files referenced by paths and desktop preferences are not included. Keep the backup in a secure location.", "接続中のサーバーから検証済みSQLiteスナップショットをダウンロードします。パスから参照する作業ファイルとデスクトップ設定は含まれません。安全な場所に保管してください。")}</p>
        <a className="session-management-backup-link" href="/desktop-api/backup/export" download>
          {t("Download full database backup", "データベース全体をダウンロード")}
        </a>
        <p>{t("You can select a backup file to upload temporarily for an integrity check. The file is deleted from the server after the check. Verification does not restore or change any data; the upload limit is 2 GiB.", "バックアップファイルを選択すると、整合性確認のため一時的にサーバーへアップロードします。確認後、サーバー上の一時ファイルは削除されます。検証によって復元・変更は行われません。上限は2 GiBです。")}</p>
        <div className="session-management-backup-controls">
          <input
            ref={backupInput}
            className="composer-file-input"
            tabIndex={-1}
            type="file"
            aria-label={t("Select a SQLite backup file", "SQLiteバックアップファイルを選択")}
            accept=".db,.sqlite,.sqlite3,application/vnd.sqlite3"
            disabled={backupBusy}
            onChange={(event) => {
              const file = event.currentTarget.files?.[0];
              event.currentTarget.value = "";
              setBackupError("");
              setBackupVerification(undefined);
              setBackupRestoreConfirmed(false);
              setBackupRestoreKey("");
              setBackupRestoreResult(undefined);
              if (file && file.size > maxBackupUploadBytes) {
                setBackupFile(undefined);
                setBackupError(t("The backup exceeds the 2 GiB upload limit.", "バックアップがアップロード上限の2 GiBを超えています。"));
                return;
              }
              setBackupFile(file);
            }}
          />
          <button type="button" className="secondary" disabled={backupBusy} onClick={() => backupInput.current?.click()}>{t("Choose a backup file", "バックアップファイルを選ぶ")}</button>
          {backupFile && <span role="status">{backupFile.name} · {formatBytes(backupFile.size)}</span>}
          <button type="button" className="secondary" disabled={!backupFile || backupBusy} onClick={() => void verifyBackup()}>
            {backupBusy ? t("Verifying…", "検証中…") : t("Verify selected backup", "選択したバックアップを検証")}
          </button>
        </div>
        {backupError && <p role="alert" className="field-error">{backupError}</p>}
        {backupVerification && <p role="status" className="session-management-notice">
          {t("SQLite integrity check passed:", "SQLite整合性確認に合格:")} {backupVerification.name} · {formatBytes(backupVerification.bytes)} · SHA-256 <code>{backupVerification.sha256}</code>. {t("Verification itself does not restore or change data.", "検証操作自体ではデータを復元・変更しません。")}
        </p>}
        {backupFile && <div className="session-management-backup-restore">
          <label>
            {t("New database file (relative to the server working folder)", "新しいデータベースファイル（サーバー作業フォルダからの相対パス）")}
            <input
              type="text"
              value={backupDestination}
              aria-label={t("New database destination", "新しいデータベースの保存先")}
              disabled={backupBusy || Boolean(backupRestoreResult)}
              onChange={(event) => {
                setBackupDestination(event.currentTarget.value);
                setBackupRestoreConfirmed(false);
                setBackupRestoreKey("");
                setBackupRestoreResult(undefined);
                setBackupError("");
              }}
            />
          </label>
          <p>{t("Restore creates a separate database file and never replaces the active database. The destination must not already exist, and its parent folder must already exist. To use the restored data, configure CREATECODE_DB with the full path and restart the server.", "復元では別のデータベースファイルを作成し、現在のデータベースは置き換えません。保存先ファイルは未作成で、親フォルダは事前に存在する必要があります。復元データを使うには、CREATECODE_DBにフルパスを設定してサーバーを再起動してください。")}</p>
          <label className="session-management-backup-confirm">
            <input
              type="checkbox"
              checked={backupRestoreConfirmed}
              disabled={!backupVerified || backupBusy || Boolean(backupRestoreResult)}
              onChange={(event) => setBackupRestoreConfirmed(event.currentTarget.checked)}
            />
            {t("I understand this creates a separate database and leaves the active database unchanged.", "別のデータベースを作成し、現在のデータベースは変更しないことを理解しました。")}
          </label>
          <button type="button" disabled={!backupVerified || !backupRestoreConfirmed || !backupDestination.trim() || backupBusy || Boolean(backupRestoreResult)} onClick={() => void restoreBackup()}>
            {backupBusy ? t("Restoring…", "復元中…") : t("Restore to a new database file", "新しいデータベースファイルへ復元")}
          </button>
        </div>}
        {backupRestoreResult && <p role="status" className="session-management-notice">
          {t("A separate database was created:", "別のデータベースを作成しました:")} <code>{backupRestoreResult.restored}</code> · {formatBytes(backupRestoreResult.bytes)} · SHA-256 <code>{backupRestoreResult.sha256}</code>. {t("The active database was not changed.", "現在のデータベースは変更されていません。")}
        </p>}
      </section>

      <section className="session-management-group" aria-labelledby="active-session-management-title">
        <h4 id="active-session-management-title">{t("Active threads", "使用中のスレッド")}</h4>
        {sessionsLoading ? <p>{t('Loading active sessions…', '使用中のスレッドを読み込み中…')}</p> : activeSessions.length ? activeSessions.map((session) => {
          const running = isRunning(session.id);
          return (
            <Fragment key={session.id}><article className="session-management-row">
              <div className="session-management-copy">
                <strong>{session.title || t("Untitled thread", "無題のスレッド")}</strong>
                <small>{session.cwd || t("No workspace", "作業フォルダなし")}</small>
                {running && <small>{waitingSessionIds?.has(session.id) ? t("Waiting for your decision. It can be archived after you answer and the run finishes.", "判断待ちです。答えて実行が終わると、アーカイブできます。") : t("Running. It can be archived after the run finishes.", "実行中です。アーカイブは実行が終わってからできます。")}</small>}
              </div>
              <div className="session-management-actions">
                <button type="button" disabled={Boolean(busySession) || running} onClick={() => void perform(session.id, "Archive", () => setSessionArchived(session.id, true))}>{t("Archive", "アーカイブ")}</button>
                {trashButton(session)}
              </div>
            </article>{trashQuestion(session)}</Fragment>
          );
        }) : <p className="session-management-empty">{t("No active threads.", "使用中のスレッドはありません。")}</p>}
      </section>

      <section className="session-management-group" aria-labelledby="archived-session-management-title">
        <h4 id="archived-session-management-title">{t("Archived", "アーカイブ")}</h4>
        {loading ? <p>{t('Loading archived sessions…', 'アーカイブを読み込み中…')}</p> : archived.length ? archived.map((session) => (
          <Fragment key={session.id}><article className="session-management-row">
            <div className="session-management-copy">
              <strong>{session.title || t("Untitled thread", "無題のスレッド")}</strong>
              <small>{session.cwd || t("No workspace", "作業フォルダなし")}</small>
            </div>
            <div className="session-management-actions">
                <button type="button" disabled={Boolean(busySession) || isRunning(session.id)} onClick={() => void perform(session.id, "Restore from archive", () => setSessionArchived(session.id, false))}>{t("Restore", "復元")}</button>
                {trashButton(session)}
            </div>
          </article>{trashQuestion(session)}</Fragment>
        )) : !loading && !loadError ? <p className="session-management-empty">{t("No archived threads.", "アーカイブはありません。")}</p> : null}
      </section>

      <section className="session-management-group" aria-labelledby="trashed-session-management-title">
        <div className="session-management-group-header">
          <h4 id="trashed-session-management-title">{t("Trash", "ゴミ箱")}</h4>
          <button
            type="button"
            className="danger"
            disabled={Boolean(busySession) || loading || !trashed.length || !admin}
            aria-describedby={!admin ? "trashed-session-admin-reason" : undefined}
            onClick={() => setConfirmingEmptyTrash(true)}
          >
            {t("Empty trash", "ゴミ箱を空にする")}
          </button>
        </div>
        {!admin && <p id="trashed-session-admin-reason" className="session-management-reason">{t("This connection's token does not have the admin scope, so the trash cannot be emptied. Individual threads can still be permanently deleted.", "この接続のトークンには管理者権限がないため、ゴミ箱は空にできません。個別のスレッドは完全に削除できます。")}</p>}
        {confirmingEmptyTrash && <ConfirmAction
          message={trashRunning ? t("Some threads in the trash are running. Stop those runs and empty the trash? This cannot be undone. All threads in the trash and their runs, scheduled runs, and temporary folders will be permanently deleted.", "ゴミ箱に実行中のスレッドがあります。実行を止めて、ゴミ箱を空にしますか？この操作は取り消せません。ゴミ箱のすべてのスレッドと、その実行・予約実行・一時フォルダが完全に削除されます。") : t("Empty the trash? This cannot be undone. All threads in the trash and their runs, scheduled runs, and temporary folders will be permanently deleted.", "ゴミ箱を空にしますか？この操作は取り消せません。ゴミ箱のすべてのスレッドと、その実行・予約実行・一時フォルダが完全に削除されます。")}
          confirmLabel={trashRunning ? t("Stop and empty trash", "止めてゴミ箱を空にする") : t("Empty trash", "ゴミ箱を空にする")}
          busy={Boolean(busySession)}
          onConfirm={emptyTrash}
          onCancel={() => setConfirmingEmptyTrash(false)}
        />}
        {loading ? <p>{t('Loading trashed sessions…', 'ゴミ箱を読み込み中…')}</p> : trashed.length ? trashed.map((session) => (
          <div className="session-management-row-block" key={session.id}>
            <article className="session-management-row">
              <div className="session-management-copy">
                <strong>{session.title || t("Untitled thread", "無題のスレッド")}</strong>
                <small>{session.cwd || t("No workspace", "作業フォルダなし")}</small>
              </div>
              <div className="session-management-actions">
                <button type="button" disabled={Boolean(busySession) || isRunning(session.id)} onClick={() => void perform(session.id, "Restore from trash", () => request(`/trash/${encodeURIComponent(session.id)}/restore`, "POST"))}>{t("Restore", "復元")}</button>
                <button type="button" className="danger" disabled={Boolean(busySession)} onClick={() => setConfirmingDelete(session.id)}>{t("Delete permanently", "完全に削除")}</button>
              </div>
            </article>
            {confirmingDelete === session.id && <ConfirmAction
              message={isRunning(session.id) ? t("This thread is running. Stop the run and delete the thread permanently? This cannot be undone. Its runs, scheduled runs, and temporary folder will also be deleted.", "このスレッドは実行中です。実行を止めて、完全に削除しますか？この操作は取り消せません。実行・予約実行・一時フォルダも削除されます。") : t("Delete this thread permanently? This cannot be undone. Its runs, scheduled runs, and temporary folder will also be deleted.", "このスレッドを完全に削除しますか？この操作は取り消せません。実行・予約実行・一時フォルダも削除されます。")}
              confirmLabel={isRunning(session.id) ? t("Stop and delete", "止めて削除") : t("Delete permanently", "完全に削除")}
              busy={Boolean(busySession)}
              onConfirm={() => deletePermanently(session.id)}
              onCancel={() => setConfirmingDelete("")}
            />}
          </div>
        )) : !loading && !loadError ? <p className="session-management-empty">{t("Trash is empty.", "ゴミ箱は空です。")}</p> : null}
      </section>
    </section>
  );
}
