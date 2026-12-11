import { useState } from "react";
import { Bookmark, BookmarkCheck, RotateCcw, Rewind, Send } from "lucide-react";
import { useI18n } from "../../i18n";
import RewindPreviewCard from "./rewindPreviewCard";

export function MarkButton({ seq, marked, onToggle }: { seq: number; marked: boolean; onToggle: (seq: number) => void }) {
  const { t } = useI18n();
  const label = marked ? t("Remove mark", "マークを解除") : t("Mark this message", "このメッセージをマーク");
  return (
    <button
      type="button"
      className={`message-action-button${marked ? " is-on" : ""}`}
      aria-pressed={marked}
      aria-label={label}
      title={label}
      onClick={() => onToggle(seq)}
    >
      {marked ? <BookmarkCheck size={14} aria-hidden="true" /> : <Bookmark size={14} aria-hidden="true" />}
    </button>
  );
}

export function SendToSessionButton({ onOpen, disabled = false }: { onOpen: () => void; disabled?: boolean }) {
  const { t } = useI18n();
  const label = t("Send to session", "別セッションへ送る");
  return (
    <button
      type="button"
      className="message-action-button"
      aria-label={label}
      title={t("Send this message to another session", "このメッセージを別のセッションへ送る")}
      disabled={disabled}
      onClick={onOpen}
    >
      <Send size={14} aria-hidden="true" />
    </button>
  );
}

function errorText(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

/**
 * "Rewind to here" on a user message. It opens the same file-aware preview the
 * Regenerate action uses, targeting the message just before this one so this
 * request and everything after it are removed. On success the caller restores
 * this message's text into the composer draft; nothing is sent automatically.
 */
export function RewindToHereButton({
  sessionID,
  targetSeq,
  onRewound,
}: {
  sessionID: string;
  targetSeq: number;
  onRewound: () => void | Promise<void>;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const label = t("Rewind to here", "ここまで巻き戻す");
  if (!open) {
    return (
      <button
        type="button"
        className="message-action-button"
        aria-label={label}
        title={t("Rewind to just before this message and put its text back in the composer", "このメッセージの直前まで巻き戻し、本文を入力欄に戻す")}
        onClick={() => setOpen(true)}
      >
        <Rewind size={14} aria-hidden="true" />
      </button>
    );
  }
  return (
    <RewindPreviewCard
      sessionID={sessionID}
      message={targetSeq}
      onCancel={() => setOpen(false)}
      onDone={async () => {
        setOpen(false);
        await onRewound();
      }}
    />
  );
}

/**
 * The Regenerate action first previews the rewind: how many messages are
 * removed and which files change, with the choice to restore files or the
 * conversation alone. When the preview cannot be offered (no target message)
 * it falls back to the small "Replace the last reply?" confirmation.
 */
export function RegenerateButton({
  onRegenerate,
  sessionID,
  targetSeq,
}: {
  onRegenerate: (alreadyRewound?: boolean) => Promise<void>;
  sessionID?: string;
  targetSeq?: number | null;
}) {
  const { t } = useI18n();
  const [state, setState] = useState<"idle" | "confirm" | "preview" | "busy">("idle");
  const [error, setError] = useState("");
  const start = async () => {
    setError("");
    setState("busy");
    try {
      await onRegenerate();
      setState("idle");
    } catch (reason) {
      setError(errorText(reason));
      setState("confirm");
    }
  };
  if (state === "idle") {
    return (
      <span className="regenerate-wrap">
        <button
          type="button"
          className="message-action-button"
          aria-label={t("Regenerate the last reply", "直前の回答を再生成")}
          title={t("Regenerate: replace the last reply with a new answer", "再生成: 直前の回答を新しい回答に置き換える")}
          onClick={() => setState(targetSeq !== null && targetSeq !== undefined && sessionID ? "preview" : "confirm")}
        >
          <RotateCcw size={14} aria-hidden="true" />
        </button>
      </span>
    );
  }
  if (state === "preview" && sessionID && typeof targetSeq === "number") {
    return (
      <>
        <span className="regenerate-wrap" aria-hidden="true" />
        <RewindPreviewCard
          sessionID={sessionID}
          message={targetSeq}
          onCancel={() => { setState("idle"); setError(""); }}
          onDone={async () => {
            setState("busy");
            try {
              await onRegenerate(true);
              setState("idle");
            } catch (reason) {
              setError(errorText(reason));
              setState("confirm");
            }
          }}
        />
      </>
    );
  }
  return (
    <span
      className="regenerate-confirm"
      role="group"
      aria-label={t("Confirm regenerate", "再生成の確認")}
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.stopPropagation();
          setState("idle");
          setError("");
        }
      }}
    >
      <span>{t("Replace the last reply?", "直前の回答を置き換えますか？")}</span>
      <button type="button" className="message-action-button is-primary" disabled={state === "busy"} onClick={() => void start()}>
        {state === "busy" ? t("Regenerating…", "再生成中…") : t("Regenerate", "再生成")}
      </button>
      <button type="button" className="message-action-button" disabled={state === "busy"} onClick={() => { setState("idle"); setError(""); }}>
        {t("Cancel", "キャンセル")}
      </button>
      {error ? <span className="regenerate-error" role="alert">{error}</span> : null}
    </span>
  );
}
