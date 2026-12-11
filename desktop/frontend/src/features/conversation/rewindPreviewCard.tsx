import { useEffect, useRef, useState } from "react";
import { AlertTriangle, FilePen, RefreshCw, RotateCcw, Trash2, Undo2 } from "lucide-react";
import { APIError, json } from "../../api";
import { useI18n } from "../../i18n";
import {
  rewindFileWord,
  rewindPreviewModel,
  rewindRequest,
  rewindSummary,
  type RewindChoice,
  type RewindPreview,
  type RewindResult,
} from "./rewindPreview";
import { useDelayedFlag } from "../app/useDelayedFlag";

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

function actionIcon(action: string) {
  const word = rewindFileWord(action);
  if (word === "deleted") return <Trash2 size={12} aria-hidden="true" />;
  if (word === "restored") return <RotateCcw size={12} aria-hidden="true" />;
  return <Undo2 size={12} aria-hidden="true" />;
}

/**
 * The inline rewind preview: a dry run reports how many messages are removed
 * and which files change, then the user picks whether files are restored or the
 * conversation alone is rewound. The real call uses the same message seq.
 */
export default function RewindPreviewCard({
  sessionID,
  message: messageSeq,
  allowCodeOnly = false,
  onDone,
  onCancel,
}: {
  sessionID: string;
  message: number;
  /** Offer "Code only" (keeps every message). Only callers that do not resend or restore text may enable it. */
  allowCodeOnly?: boolean;
  onDone: (result: RewindResult) => void | Promise<void>;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [preview, setPreview] = useState<RewindPreview | null>(null);
  const [state, setState] = useState<"loading" | "ready" | "failed" | "applying" | "done">("loading");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [result, setResult] = useState<RewindResult | null>(null);
  const [choice, setChoice] = useState<RewindChoice>("messages-and-files");
  const token = useRef(0);
  const groupRef = useRef<HTMLDivElement>(null);
  const slowLoad = useDelayedFlag(state === "loading");
  const slowApply = useDelayedFlag(state === "applying");

  const loadPreview = async () => {
    const mine = ++token.current;
    const live = () => mine === token.current;
    setState("loading");
    setError("");
    setNotice("");
    try {
      const value = await json<RewindPreview>(
        `/sessions/${encodeURIComponent(sessionID)}/rewind`,
        "POST",
        rewindRequest(messageSeq, "preview"),
      );
      if (!live()) return;
      setPreview(value);
      setState("ready");
    } catch (reason) {
      if (!live()) return;
      setError(message(reason));
      setState("failed");
    }
  };

  useEffect(() => {
    void loadPreview();
    return () => {
      token.current++;
    };
  }, [sessionID, messageSeq]);

  useEffect(() => {
    const node = groupRef.current;
    if (!node) return;
    node.querySelector<HTMLButtonElement>("button")?.focus();
  }, [state]);

  async function apply(next: RewindChoice) {
    if (state === "applying") return;
    const choice = next;
    setChoice(next);
    setState("applying");
    setError("");
    setNotice("");
    try {
      const value = await json<RewindResult>(
        `/sessions/${encodeURIComponent(sessionID)}/rewind`,
        "POST",
        rewindRequest(messageSeq, choice),
      );
      setResult(value);
      setState("done");
      await onDone(value);
    } catch (reason) {
      const status = reason instanceof APIError ? reason.status : undefined;
      setError(message(reason));
      setState("ready");
      if (status === undefined || status === 0 || status >= 500) {
        setNotice(t(
          "The rewind result may be partial or unknown. Reload the conversation before trying another rewind.",
          "巻き戻しが一部だけ完了したか、結果を確認できない可能性があります。別の操作を行う前に会話を再読み込みしてください。",
        ));
      }
      void loadPreview();
    }
  }

  const model = rewindPreviewModel(preview);

  return (
    <div
      className="rewind-preview"
      role="group"
      aria-label={t("Rewind preview", "巻き戻しのプレビュー")}
      onKeyDown={(event) => {
        if (event.key === "Escape" && state !== "applying") {
          event.stopPropagation();
          onCancel();
        }
      }}
      ref={groupRef}
    >
      <div className="rewind-preview-head">
        <FilePen size={13} aria-hidden="true" />
        <span>{t("Before rewinding, review what changes", "巻き戻す前に、変更内容を確認してください")}</span>
      </div>

      {state === "loading" && slowLoad && <p className="subtle" role="status">{t("Checking what the rewind would change…", "巻き戻しで変わる内容を確認中…")}</p>}
      {state === "failed" && (
        <div className="rewind-preview-error" role="alert">
          <p>{error}</p>
          <button type="button" className="secondary" onClick={() => void loadPreview()}>
            <RefreshCw size={12} aria-hidden="true" /> {t("Retry", "再試行")}
          </button>
        </div>
      )}

      {(state === "ready" || state === "applying") && preview && (
        <>
          <p className="rewind-preview-count">
            {allowCodeOnly
              ? t(`Rewinding the conversation removes ${model.removedMessages} message(s); Code only keeps them.`, `会話を巻き戻すと${model.removedMessages}件のメッセージが削除されます。「コードのみ」では残ります。`)
              : t(`${model.removedMessages} message(s) will be removed.`, `${model.removedMessages}件のメッセージが削除されます。`)}
          </p>
          {model.files.length > 0 ? (
            <>
              <span className="rewind-preview-label">{t("These files will change", "次のファイルが変わります")}</span>
              <ul className="rewind-preview-files">
                {model.files.map((file) => {
                  const word = rewindFileWord(file.action);
                  return (
                    <li key={file.path} className={`rewind-file is-${word}`}>
                      {actionIcon(file.action)}
                      <code className="rewind-file-path" title={file.path}>{file.path}</code>
                      <small>
                        {word === "deleted" ? t("delete", "削除") : word === "restored" ? t("restore", "復元") : t("modify", "変更")}
                      </small>
                    </li>
                  );
                })}
              </ul>
            </>
          ) : model.messagesOnly ? (
            <p className="subtle">{t("No files change; only the conversation is rewound.", "ファイルは変わらず、会話のみを巻き戻します。")}</p>
          ) : (
            <p className="subtle">{t("No files are recorded for this point.", "この位置のファイル記録はありません。")}</p>
          )}
          {notice && <p className="rewind-preview-warning" role="status">{notice}</p>}
          {error && <p className="field-error" role="alert">{error}</p>}
          <div className="rewind-preview-actions">
            <button
              type="button"
              className="primary"
              disabled={state === "applying" || model.nothingToDo}
              onClick={() => void apply("messages-and-files")}
            >
              {slowApply && choice === "messages-and-files" ? <RefreshCw size={12} className="spinning" aria-hidden="true" /> : null}
              {t("Code and conversation", "コードと会話")}
            </button>
            <button
              type="button"
              className="secondary"
              disabled={state === "applying" || model.removedMessages <= 0}
              onClick={() => void apply("messages-only")}
            >
              {slowApply && choice === "messages-only" ? <RefreshCw size={12} className="spinning" aria-hidden="true" /> : null}
              {t("Conversation only", "会話のみ")}
            </button>
            {allowCodeOnly && <button
              type="button"
              className="secondary"
              disabled={state === "applying" || model.files.length === 0}
              title={t("Restore the files and keep every message", "ファイルを戻し、メッセージはすべて残します")}
              onClick={() => void apply("files-only")}
            >
              {slowApply && choice === "files-only" ? <RefreshCw size={12} className="spinning" aria-hidden="true" /> : null}
              {t("Code only", "コードのみ")}
            </button>}
            <button type="button" className="secondary" disabled={state === "applying"} onClick={onCancel}>
              {t("Cancel", "キャンセル")}
            </button>
          </div>
          {model.nothingToDo && <p className="subtle">{t("Nothing to rewind at this point.", "この位置では巻き戻す内容がありません。")}</p>}
        </>
      )}

      {state === "done" && result && (
        <div className="rewind-preview-result" role="status">
          <strong>{t("Rewind completed", "巻き戻しが完了しました")}</strong>
          <span>{rewindSummary(result, t)}</span>
          <div className="rewind-preview-actions">
            <button type="button" className="primary" onClick={onCancel}>{t("Done", "閉じる")}</button>
          </div>
        </div>
      )}

      <p className="rewind-preview-hint" role="note">
        <AlertTriangle size={11} aria-hidden="true" /> {t("Files are restored one at a time; a failure can leave them partly restored.", "ファイルは1つずつ復元されるため、失敗時は一部だけ復元される場合があります。")}
      </p>
    </div>
  );
}
