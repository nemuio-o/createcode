import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, RefreshCw, Undo2, X } from "lucide-react";
import { APIError, json, query } from "../../api";
import { useI18n } from "../../i18n";
import { useBackdropPress } from "../app/useBackdropPress";

type CheckpointItem = {
  path: string;
  existed: boolean;
  action: "restored" | "modified" | "deleted" | "";
};
type Preview = { items: CheckpointItem[]; revision: string };
type RestoreResult = { restored: number; deleted: number };

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

export default function CheckpointRestoreDialog({
  sessionID,
  cwd,
  blockedReason,
  onClose,
  onApplied,
}: {
  sessionID: string;
  cwd: string;
  blockedReason?: string;
  onClose: () => void;
  onApplied: () => void;
}) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const requestSequence = useRef(0);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [result, setResult] = useState<RestoreResult | null>(null);

  const previewPath = `/sessions/${encodeURIComponent(sessionID)}/checkpoints${query({ cwd })}`;
  const loadPreview = useCallback(async (keepNotice = false) => {
    const sequence = ++requestSequence.current;
    setLoading(true);
    setPreview(null);
    setError("");
    if (!keepNotice) setNotice("");
    try {
      const next = await json<Preview>(previewPath);
      if (sequence === requestSequence.current) {
        setPreview(next);
        setSelectedPaths(next.items.filter((item) => item.action).map((item) => item.path));
      }
    } catch (reason) {
      if (sequence === requestSequence.current) setError(errorMessage(reason));
    } finally {
      if (sequence === requestSequence.current) setLoading(false);
    }
  }, [previewPath]);

  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    node.showModal();
    void loadPreview();
    return () => {
      requestSequence.current++;
      if (node.open) node.close();
    };
  }, [loadPreview]);

  async function restore() {
    if (!preview || !preview.revision || selectedPaths.length === 0 || blockedReason || submitting) return;
    setSubmitting(true);
    setError("");
    setNotice("");
    setResult(null);
    try {
      const restored = await json<RestoreResult>(
        `/sessions/${encodeURIComponent(sessionID)}/revert`,
        "POST",
        { cwd, expectedRevision: preview.revision, selectedPaths },
      );
      setResult(restored);
      setPreview({ items: [], revision: "" });
      onApplied();
    } catch (reason) {
      const status = reason instanceof APIError ? reason.status : undefined;
      setPreview(null);
      setError(status === 409
        ? t("The workspace changed or this thread is still active. The latest preview is being reloaded.", "作業フォルダが変更されたか、このスレッドが実行中です。最新のプレビューを再読み込みします。")
        : errorMessage(reason));
      if (status === undefined || status === 0 || status >= 500) {
        setNotice(t(
          "The restore result may be partial or unknown. Some files may already have changed. Review the refreshed list before choosing another restore.",
          "復元が一部だけ完了したか、結果を確認できない可能性があります。ファイルが一部変更済みの場合があるため、再度復元する前に更新後の一覧を確認してください。",
        ));
      }
      try {
        const refreshed = await json<Preview>(previewPath);
        setPreview(refreshed);
        setSelectedPaths(refreshed.items.filter((item) => item.action).map((item) => item.path));
      } catch (refreshError) {
        setError((message) => `${message} ${t("The latest file state could not be checked. Do not retry until the server is reachable.", "最新のファイル状態を確認できませんでした。サーバーに接続できるまで再試行しないでください。")} ${errorMessage(refreshError)}`);
      }
    } finally {
      setSubmitting(false);
    }
  }

  const changes = preview?.items.filter((item) => item.action) || [];
  const selectedSet = new Set(selectedPaths);
  const allSelected = changes.length > 0 && changes.every((item) => selectedSet.has(item.path));
  const actionLabel = (action: CheckpointItem["action"]) => {
    switch (action) {
      case "restored": return t("Recreate from before the thread", "スレッド開始前の内容で再作成");
      case "modified": return t("Replace with before-thread contents", "スレッド開始前の内容に置き換え");
      case "deleted": return t("Delete file created by this thread", "このスレッドで作成されたファイルを削除");
      default: return "";
    }
  };

  useBackdropPress(dialog, () => { if (!submitting) onClose(); });

  return <dialog
    ref={dialog}
    className="dialog checkpoint-restore-dialog"
    aria-label={t("Restore thread files", "スレッドのファイルを復元")}
    onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
  >
    <div className="dialog-header">
      <h2>{t("Restore files to before this thread", "ファイルをスレッド開始前に戻す")}</h2>
      <button type="button" className="icon" aria-label={t("Close dialog", "ダイアログを閉じる")} disabled={submitting} onClick={onClose}><X size={18} /></button>
    </div>
    <div className="dialog-body checkpoint-restore-body">
      <p className="dialog-description">{t(
        "CreateCode saves before-versions for files changed through its write and edit tools. Files changed directly by shell commands are not included. Restore uses saved versions; it does not create a new checkpoint.",
        "CreateCodeの書き込み・編集ツールで変更したファイルは、変更前の内容を自動保存します。シェルから直接変更したファイルは対象外です。復元では保存済みの内容を使い、新しいチェックポイントは作成しません。",
      )}</p>
      {!notice && <div className="checkpoint-restore-warning" role="note">
        <AlertTriangle size={16} />
        <span>{t(
          "Files are restored one at a time. If an error occurs, some may already be restored. Refresh and review the list before trying again.",
          "ファイルは1つずつ復元されます。エラー時に一部だけ復元済みの場合があります。再度操作する前に一覧を更新して確認してください。",
        )}</span>
      </div>}
      {blockedReason && <p className="checkpoint-restore-blocked" role="status">{blockedReason}</p>}
      {error && <p className="field-error" role="alert">{error}</p>}
      {notice && <p className="checkpoint-restore-warning" role="status">{notice}</p>}
      {result ? (
        <div className="checkpoint-restore-result" role="status">
          <strong>{t("Restore completed", "復元が完了しました")}</strong>
          <span>{t(`${result.restored} file(s) restored; ${result.deleted} created file(s) deleted.`, `${result.restored}件を復元し、作成された${result.deleted}件を削除しました。`)}</span>
        </div>
      ) : loading ? (
        <p role="status">{t("Reviewing saved files…", "保存済みファイルを確認中…")}</p>
      ) : preview && changes.length === 0 ? (
        <p className="subtle" role="status">{t("No saved file changes need restoring for this thread.", "このスレッドで復元が必要な保存済みファイルはありません。")}</p>
      ) : preview ? (
        <>
          <div className="checkpoint-restore-selection">
            <p className="checkpoint-restore-count">{t(
              `${selectedPaths.length} of ${changes.length} file(s) selected`,
              `${changes.length}件中${selectedPaths.length}件を選択中`,
            )}</p>
            <button type="button" className="text-button" onClick={() => setSelectedPaths(allSelected ? [] : changes.map((item) => item.path))}>
              {allSelected ? t("Clear selection", "選択を解除") : t("Select all", "すべて選択")}
            </button>
          </div>
          <ul className="checkpoint-restore-list">
            {changes.map((item) => <li key={item.path}>
              <label className="checkpoint-restore-file">
                <input
                  type="checkbox"
                  checked={selectedSet.has(item.path)}
                  onChange={(event) => setSelectedPaths((current) => event.target.checked
                    ? [...current, item.path]
                    : current.filter((path) => path !== item.path))}
                />
                <code title={item.path}>{item.path}</code>
              </label>
              <span className={item.action === "deleted" ? "checkpoint-restore-action destructive" : "checkpoint-restore-action"}>{actionLabel(item.action)}</span>
            </li>)}
          </ul>
        </>
      ) : null}
      <div className="dialog-actions checkpoint-restore-actions">
        {result ? <button type="button" className="primary" onClick={onClose}>{t("Done", "閉じる")}</button> : <>
          <button type="button" className="secondary" disabled={loading || submitting} onClick={() => void loadPreview(true)}><RefreshCw size={14} />{t("Refresh preview", "プレビューを更新")}</button>
          <button type="button" className="secondary" disabled={submitting} onClick={onClose}>{t("Cancel", "キャンセル")}</button>
          <button type="button" className="primary checkpoint-restore-apply" disabled={loading || submitting || !preview || selectedPaths.length === 0 || !preview.revision || !!blockedReason} onClick={() => void restore()}>
            <Undo2 size={14} />{submitting ? t("Restoring…", "復元中…") : t(`Restore ${selectedPaths.length} selected file(s)`, `選択した${selectedPaths.length}件を復元`)}
          </button>
        </>}
      </div>
    </div>
  </dialog>;
}
