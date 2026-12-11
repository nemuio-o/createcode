import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { RefreshCw, X } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { contextSummaryLabel, groupContextParts, normalizeContext, tokenCountLabel, type ContextPart, type ContextResponse } from "./contextParts";

function errorText(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

function kindLabel(kind: string, t: (en: string, ja: string) => string): string {
  switch (kind) {
    case "system": return t("System", "システム");
    case "rules": return t("Rules", "ルール");
    case "memory": return t("Memory", "メモリ");
    case "skill": return t("Skills", "スキル");
    case "agent": return t("Agent", "エージェント");
    case "tools": return t("Tools", "ツール");
    case "attachment": return t("Attachments", "添付");
    default: return t("Other", "その他");
  }
}

/**
 * Lists everything the model receives for this session, grouped by kind. Text
 * is read-only and shown pre-wrapped inside a scrollable region. Rendered as a
 * native modal <dialog> (showModal) like the attachment browser.
 */
export function ContextPanelDialog({ sessionID, onClose }: { sessionID: string; onClose: () => void }) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const previousFocus = useRef<HTMLElement | null>(null);
  const requestVersion = useRef(0);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const [data, setData] = useState<ContextResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const version = ++requestVersion.current;
    setLoading(true);
    setError("");
    try {
      const result = await json<ContextResponse>(`/sessions/${encodeURIComponent(sessionID)}/context`);
      if (version !== requestVersion.current) return;
      setData(normalizeContext(result));
    } catch (reason) {
      if (version !== requestVersion.current) return;
      setError(errorText(reason));
    } finally {
      if (version === requestVersion.current) setLoading(false);
    }
  }, [sessionID]);

  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    node.showModal();
    void load();
    return () => {
      requestVersion.current++;
      if (node.open) node.close();
      previousFocus.current?.focus?.();
    };
  }, [load]);

  const groups = data ? groupContextParts(data.parts) : [];

  return createPortal(
    <dialog
      ref={dialog}
      className="context-panel-dialog"
      aria-labelledby="context-panel-title"
      onCancel={(event) => {
        event.preventDefault();
        closeRef.current();
      }}
      onClick={(event) => {
        if (event.target !== event.currentTarget) return;
        const rect = event.currentTarget.getBoundingClientRect();
        if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) closeRef.current();
      }}
    >
      <header className="context-panel-header">
        <div>
          <h2 id="context-panel-title">{t("What the AI sees", "AI に見えているもの")}</h2>
          {data && !loading ? (
            <p className="context-panel-summary">{contextSummaryLabel(data, t)}</p>
          ) : null}
        </div>
        <div className="context-panel-actions">
          <button type="button" className="message-action-button" aria-label={t("Refresh", "更新")} title={t("Refresh", "更新")} onClick={() => void load()} disabled={loading}>
            <RefreshCw size={15} aria-hidden="true" />
          </button>
          <button type="button" className="message-action-button" aria-label={t("Close", "閉じる")} title={t("Close", "閉じる")} onClick={onClose}>
            <X size={15} aria-hidden="true" />
          </button>
        </div>
      </header>
      <div className="context-panel-body" aria-busy={loading}>
        {loading && !data ? <p className="context-panel-note" role="status">{t("Loading…", "読み込み中…")}</p> : null}
        {error ? (
          <p className="field-error" role="alert">{error}</p>
        ) : null}
        {data && !loading && groups.length === 0 && !error ? (
          <p className="context-panel-note">{t("No instruction blocks are loaded for this session.", "このセッションには指示ブロックがありません。")}</p>
        ) : null}
        {groups.map((group) => (
          <section className="context-group" key={group.kind}>
            <h3 className="context-group-title">
              <span>{kindLabel(group.kind, t)}</span>
              <small>{tokenCountLabel(group.tokens, t)}</small>
            </h3>
            <ul className="context-part-list">
              {group.parts.map((part, index) => <ContextPartRow key={`${group.kind}-${index}-${part.name}`} part={part} showTokens={group.parts.length > 1} />)}
            </ul>
          </section>
        ))}
      </div>
    </dialog>,
    document.body,
  );
}

/** `showTokens` is off when the part is its group's only one: the group title already says the same count. */
function ContextPartRow({ part, showTokens }: { part: ContextPart; showTokens: boolean }) {
  const { t } = useI18n();
  const name = part.name || t("(unnamed)", "（名前なし）");
  return (
    <li className="context-part">
      <div className="context-part-head">
        <span className="context-part-name">{name}</span>
        {part.path ? <small className="context-part-path" title={part.path}>{part.path}</small> : null}
        {showTokens ? <span className="context-part-tokens">{tokenCountLabel(part.tokens, t)}</span> : null}
      </div>
      {part.text?.trim() ? (
        <details className="context-part-text">
          <summary>{t("Show text", "本文を表示")}</summary>
          <pre tabIndex={0} aria-label={t(`${name} text`, `${name} の本文`)}>{part.text}</pre>
        </details>
      ) : null}
    </li>
  );
}
