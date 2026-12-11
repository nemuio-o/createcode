import { useEffect, useId, useMemo, useRef, useState } from "react";
import { Search, X } from "lucide-react";
import { useI18n } from "../../i18n";
import type { Session } from "../../api";
import { clampTargetIndex, filterSendTargets, moveTargetIndex } from "./sendToSession";

function folderName(path: string) {
  return path.split(/[\\/]/).filter(Boolean).at(-1) || path;
}

/**
 * Picks another session for the quoted block. Choosing a session only opens
 * it and fills its draft; this dialog never sends the message itself.
 *
 * Follows the same ARIA combobox + listbox pattern as the quick switcher:
 * Arrow keys move the highlight, Enter opens the highlighted session, and
 * Escape closes and returns focus.
 *
 * Rendered as a native modal <dialog> so showModal() traps focus and makes the
 * page behind it inert.
 */
export function SendToSessionDialog({
  text,
  fromTitle,
  sessions,
  currentID,
  onPick,
  onClose,
}: {
  text: string;
  fromTitle: string;
  sessions: Session[];
  currentID: string;
  onPick: (session: Session) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const id = useId();
  const listId = `${id}-list`;
  const optionId = (index: number) => `${id}-option-${index}`;
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const dialog = useRef<HTMLDialogElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const previousFocus = useRef<HTMLElement | null>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const targets = useMemo(() => filterSendTargets(sessions, currentID, query), [sessions, currentID, query]);

  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    node.showModal();
    searchRef.current?.focus();
    return () => {
      if (node.open) node.close();
      previousFocus.current?.focus?.();
    };
  }, []);

  useEffect(() => {
    setActive((value) => clampTargetIndex(value, targets.length));
  }, [targets.length]);

  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest" });
  }, [active, targets]);

  const choose = (index: number) => {
    const session = targets[index];
    if (!session) return;
    onPick(session);
    onClose();
  };

  return (
    <dialog
      ref={dialog}
      className="send-session-dialog"
      aria-labelledby="send-session-title"
      onCancel={(event) => {
        event.preventDefault();
        closeRef.current();
      }}
      onClick={(event) => {
        if (event.target !== event.currentTarget) return;
        const rect = event.currentTarget.getBoundingClientRect();
        if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) onClose();
      }}
    >
      <div className="send-session-header">
        <h2 id="send-session-title">{t("Send to another session", "別のセッションへ送る")}</h2>
        <button type="button" className="message-action-button" aria-label={t("Close", "閉じる")} title={t("Close", "閉じる")} onClick={onClose}>
          <X size={15} aria-hidden="true" />
        </button>
      </div>
      <p className="send-session-note">
        {t("The message is added to that session's draft as a quote. Nothing is sent.", "メッセージは引用としてそのセッションの下書きに追加されます。送信はしません。")}
      </p>
      <p className="send-session-preview" title={text}>
        <span>{t("From", "送信元")} {fromTitle || t("this session", "このセッション")}:</span> {text.replace(/\s+/g, " ").trim().slice(0, 160)}
      </p>
      <label className="send-session-search">
        <Search size={14} aria-hidden="true" />
        <input
          ref={searchRef}
          type="text"
          role="combobox"
          aria-expanded={targets.length > 0}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={targets.length ? optionId(active) : undefined}
          value={query}
          placeholder={t("Search sessions by name or folder", "名前やフォルダでセッションを検索")}
          aria-label={t("Search sessions", "セッションを検索")}
          spellCheck={false}
          onChange={(event) => {
            setQuery(event.target.value);
            setActive(0);
          }}
          onKeyDown={(event) => {
            if (event.key === "ArrowDown" || event.key === "ArrowUp") {
              if (!targets.length) return;
              event.preventDefault();
              const step = event.key === "ArrowDown" ? 1 : -1;
              setActive((index) => moveTargetIndex(index, targets.length, step));
            } else if (event.key === "Enter") {
              if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
              if (!targets.length) return;
              event.preventDefault();
              choose(active);
            }
          }}
        />
      </label>
      {targets.length ? (
        <div
          className="send-session-list"
          role="listbox"
          id={listId}
          aria-label={t("Other sessions", "他のセッション")}
          ref={list}
        >
          {targets.map((session, index) => (
            <div
              key={session.id}
              id={optionId(index)}
              role="option"
              aria-selected={index === active}
              className={`send-session-item${index === active ? " active" : ""}`}
              onMouseMove={() => index !== active && setActive(index)}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => choose(index)}
            >
              <strong>{session.title || t("Untitled session", "無題のセッション")}</strong>
              <small>{folderName(session.cwd) || t("No working folder", "作業フォルダなし")}</small>
            </div>
          ))}
        </div>
      ) : (
        <p className="send-session-empty">{t("No other sessions match.", "一致する他のセッションはありません。")}</p>
      )}
    </dialog>
  );
}
