import { useCallback, useEffect, useRef, useState } from "react";
import { Bookmark, X } from "lucide-react";
import { useI18n } from "../../i18n";
import type { StoredMessage } from "../../api";
import { excerpt } from "./messageActions";
import { loadMarks, markedMessages, marksStorageKey, saveMarks, toggleMark, type Marks } from "./marks";

/** Marks for the current server and session, kept on this device. */
export function useMarks(server: string, sessionID: string) {
  const key = marksStorageKey(server, sessionID);
  const [marks, setMarks] = useState<Marks>(() => loadMarks(key));
  useEffect(() => {
    setMarks(loadMarks(key));
  }, [key]);
  const toggle = useCallback((seq: number) => {
    setMarks((current) => {
      const next = toggleMark(current, seq);
      saveMarks(key, next);
      return next;
    });
  }, [key]);
  return { marks, toggle };
}

export function MarksButton({
  messages,
  marks,
  onJump,
  onToggle,
}: {
  messages: StoredMessage[];
  marks: Marks;
  onJump: (seq: number) => void;
  onToggle: (seq: number) => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const wrapper = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const marked = markedMessages(messages, marks);

  useEffect(() => {
    if (!open) return;
    panel.current?.querySelector<HTMLElement>("button")?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        setOpen(false);
        trigger.current?.focus();
        return;
      }
      if (event.key !== "Tab" || !panel.current) return;
      const buttons = [...panel.current.querySelectorAll<HTMLElement>("button")];
      if (!buttons.length) return;
      const first = buttons[0];
      const last = buttons[buttons.length - 1];
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    const onPointer = (event: PointerEvent) => {
      if (event.target instanceof Node && !wrapper.current?.contains(event.target)) setOpen(false);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onPointer);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onPointer);
    };
  }, [open]);

  return (
    <div className="marks-control" ref={wrapper}>
      <button
        ref={trigger}
        type="button"
        className="marks-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls="conversation-marks-popover"
        onClick={() => setOpen((value) => !value)}
        title={t("Marks in this session", "このセッションのマーク")}
      >
        <Bookmark size={16} aria-hidden="true" />
        <span>{t("Marks", "マーク")}</span>
        {marked.length > 0 ? <span className="marks-count">{marked.length}</span> : null}
      </button>
      {open ? (
        <div id="conversation-marks-popover" className="marks-popover" role="dialog" aria-label={t("Marks in this session", "このセッションのマーク")} ref={panel}>
          <h2>{t("Marks in this session", "このセッションのマーク")}</h2>
          {marked.length === 0 ? (
            <p className="marks-empty">{t("Use the mark button on a message to keep it here.", "メッセージのマークボタンで、ここに残せます。")}</p>
          ) : (
            <ul className="marks-list">
              {marked.map((item) => (
                <li className="marks-row" key={item.seq}>
                  <button
                    type="button"
                    className="marks-jump"
                    onClick={() => {
                      setOpen(false);
                      onJump(item.seq);
                    }}
                  >
                    <span className="marks-role">{item.role === "user" ? t("You", "あなた") : item.role === "assistant" ? "CreateCode" : item.role}</span>
                    <span className="marks-text" title={item.text}>{excerpt(item.text) || t("(no text)", "（本文なし）")}</span>
                  </button>
                  <button
                    type="button"
                    className="message-action-button"
                    aria-label={t("Remove this mark", "このマークを解除")}
                    title={t("Remove this mark", "このマークを解除")}
                    onClick={() => onToggle(item.seq)}
                  >
                    <X size={13} aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      ) : null}
    </div>
  );
}
