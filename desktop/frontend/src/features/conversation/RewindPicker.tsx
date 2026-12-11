import { useEffect, useRef, useState } from "react";
import { Rewind, X } from "lucide-react";
import { useI18n } from "../../i18n";
import RewindPreviewCard from "./rewindPreviewCard";
import type { RewindResult } from "./rewindPreview";

export type RewindPoint = { seq: number; text: string };

/** The most recent user requests, newest first, that a rewind can return to. */
export function rewindPoints(messages: Array<{ Seq: number; Message: { role: string; content?: string } }>, limit = 8): RewindPoint[] {
  return messages
    .filter((message) => message.Message.role === "user" && message.Seq > 0 && !!message.Message.content?.trim())
    .map((message) => ({ seq: message.Seq, text: message.Message.content!.trim() }))
    .reverse()
    .slice(0, limit);
}

/**
 * Opened by Esc twice or `/rewind`: pick the request to go back to, then the
 * preview offers code and conversation, conversation only, or code only.
 * Rewinding the conversation puts the chosen request back in the composer.
 */
export default function RewindPicker({
  sessionID,
  points,
  busy = false,
  onClose,
  onRewound,
}: {
  sessionID: string;
  points: RewindPoint[];
  /** A run is active: the server refuses rewinds until it stops. */
  busy?: boolean;
  onClose: () => void;
  onRewound: (point: RewindPoint, result: RewindResult) => void | Promise<void>;
}) {
  const { t } = useI18n();
  const [chosen, setChosen] = useState<RewindPoint | null>(null);
  const listRef = useRef<HTMLOListElement>(null);
  useEffect(() => {
    if (!chosen) listRef.current?.querySelector<HTMLButtonElement>("button")?.focus();
  }, [chosen]);
  // Escape closes the list; inside a preview it first returns to the list.
  useEffect(() => {
    if (chosen) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      event.preventDefault();
      onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [chosen, onClose]);
  return (
    <div
      className="rewind-picker"
      role="group"
      aria-label={t("Rewind", "巻き戻し")}
    >
      <header className="rewind-picker-head">
        <Rewind size={14} aria-hidden="true" />
        <strong>{t("Rewind to before a request", "依頼の直前まで巻き戻す")}</strong>
        <button type="button" className="icon-button" aria-label={t("Close rewind", "巻き戻しを閉じる")} onClick={onClose}>
          <X size={14} aria-hidden="true" />
        </button>
      </header>
      {chosen ? (
        <RewindPreviewCard
          sessionID={sessionID}
          message={chosen.seq - 1}
          allowCodeOnly
          onCancel={() => setChosen(null)}
          onDone={async (result) => {
            await onRewound(chosen, result);
          }}
        />
      ) : busy ? (
        <p className="subtle" role="status">{t("Stop the current run before rewinding.", "巻き戻す前に、実行中のRunを止めてください。")}</p>
      ) : points.length === 0 ? (
        <p className="subtle">{t("There is no earlier request to rewind to.", "巻き戻せる以前の依頼はありません。")}</p>
      ) : (
        <ol className="rewind-picker-list" ref={listRef}>
          {points.map((point) => (
            <li key={point.seq}>
              <button
                type="button"
                className="rewind-picker-item"
                onClick={() => setChosen(point)}
                onKeyDown={(event) => {
                  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
                  event.preventDefault();
                  const item = event.currentTarget.parentElement;
                  const next = (event.key === "ArrowDown" ? item?.nextElementSibling : item?.previousElementSibling)?.querySelector("button");
                  (next as HTMLButtonElement | null | undefined)?.focus();
                }}
              >
                {point.text}
              </button>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}
