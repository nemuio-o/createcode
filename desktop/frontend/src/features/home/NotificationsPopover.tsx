import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Bell, CheckCheck, Link2, Unlink, X } from "lucide-react";
import type { Notice } from "../../api";
import { displayDate } from "../../state";
import { useI18n } from "../../i18n";
import { waitingKindWord } from "../app/waiting";
import { stateWordLabel, type StateWord, type Translate } from "../conversation/stateWords";

const NOTICE_WORDS: Record<string, StateWord> = {
  completed: "completed", "run.completed": "completed", "run_completed": "completed", "task.completed": "completed", "task_completed": "completed",
  error: "failed", failed: "failed", "run.failure": "failed", cancelled: "stopped", "run.interrupted": "unknown",
};

/** The word a notice shares with the lists, Home and the thread itself. */
function noticeWord(notice: Notice, t: Translate): string {
  if (notice.type === "approval") return `${stateWordLabel("needs-you", t)}${t(": ", "：")}${waitingKindWord("approval", t)}`;
  const word = NOTICE_WORDS[notice.type];
  return word ? stateWordLabel(word, t) : notice.type.replace(/[_.-]+/g, " ");
}

export default function NotificationsPopover({
  notices,
  onReadNotice,
  onReadAll,
  onCorrelate,
  onUnlink,
  threadTitle,
  waitingFor,
}: {
  notices: Notice[];
  onReadNotice: (notice: Notice) => void | Promise<void>;
  onReadAll: () => void | Promise<void>;
  onCorrelate: (source: Notice, target: Notice) => Promise<boolean>;
  onUnlink: (notice: Notice) => Promise<boolean>;
  threadTitle?: (sessionID: string) => string | undefined;
  /** What the thread waits for now, in the shared words; empty when nothing waits. */
  waitingFor?: (sessionID: string) => string;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLElement>(null);
  const [position, setPosition] = useState({ top: 52, left: 12, width: 380 });
  const [correlationSourceId, setCorrelationSourceId] = useState<number | null>(null);
  const [correlationMessage, setCorrelationMessage] = useState("");
  const unread = notices.filter((notice) => !notice.read_at).length;
  const orderedNotices = [...notices].sort((a, b) => Number(!!a.read_at) - Number(!!b.read_at) || b.created_at - a.created_at);
  // A thread that finished a run and still waits for a decision is not done: its newest notice says so.
  const newest = new Map<string, Notice>();
  for (const notice of notices) if (notice.session && (newest.get(notice.session)?.created_at ?? -1) < notice.created_at) newest.set(notice.session, notice);
  const stillWaits = (notice: Notice) => NOTICE_WORDS[notice.type] === "completed" && !!notice.session && newest.get(notice.session) === notice ? waitingFor?.(notice.session) || "" : "";
  const correlationSource = notices.find((notice) => notice.id === correlationSourceId);

  useEffect(() => {
    if (correlationSourceId !== null && !correlationSource) setCorrelationSourceId(null);
  }, [correlationSource, correlationSourceId]);

  async function handleCorrelation(notice: Notice) {
    const eligible = (item: Notice) => item.category === "run_failure" && !!item.incident_id?.trim() &&
      Number.isSafeInteger(item.opened_at) && (item.opened_at ?? 0) > 0 && !!item.session;
    if (!eligible(notice)) return;
    if (correlationSource) {
      if (correlationSource.id === notice.id) {
        setCorrelationSourceId(null);
        setCorrelationMessage(t("Linking canceled.", "関連付けをキャンセルしました。"));
        return;
      }
      if (!eligible(correlationSource) || correlationSource.session !== notice.session || correlationSource.incident_id === notice.incident_id) {
        setCorrelationMessage(t("Choose a different incident from the same thread.", "同じスレッド内の別インシデントを選んでください。"));
        return;
      }
      if (!(await onCorrelate(correlationSource, notice))) return;
      setCorrelationSourceId(null);
      setCorrelationMessage(t("Run failures linked as a recurrence.", "実行失敗を再発として関連付けました。"));
      return;
    }
    if (notice.correlation_id) {
      if (!(await onUnlink(notice))) return;
      setCorrelationMessage(t("Incident unlinked.", "インシデントの関連付けを解除しました。"));
      return;
    }
    setCorrelationSourceId(notice.id);
    setCorrelationMessage(t("Choose another run failure in the same thread.", "同じスレッド内の別の実行失敗を選んでください。"));
  }

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      const inside = event.target instanceof Node && (anchor.current?.contains(event.target) || panel.current?.contains(event.target));
      if (!inside) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      setOpen(false);
      trigger.current?.focus();
    };
    document.addEventListener("pointerdown", onPointerDown);
    window.addEventListener("keydown", onKeyDown);
    panel.current?.focus();
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  useLayoutEffect(() => {
    if (!open) return;
    const updatePosition = () => {
      const bounds = trigger.current?.getBoundingClientRect();
      if (!bounds) return;
      const width = Math.min(380, Math.max(180, window.innerWidth - 24));
      const panelHeight = panel.current?.getBoundingClientRect().height || 240;
      const left = Math.max(12, Math.min(bounds.left, window.innerWidth - width - 12));
      const top = Math.max(12, Math.min(bounds.bottom + 8, window.innerHeight - panelHeight - 12));
      setPosition({ top, left, width });
    };
    updatePosition();
    window.addEventListener("resize", updatePosition);
    window.addEventListener("scroll", updatePosition, true);
    return () => {
      window.removeEventListener("resize", updatePosition);
      window.removeEventListener("scroll", updatePosition, true);
    };
  }, [open, orderedNotices.length]);

  const popover = open && <section id="notification-popover" ref={panel} className="notification-popover" role="dialog" aria-label={t("Notifications", "通知")} tabIndex={-1} style={position}>
      <header className="notification-popover-header">
        <div><h2>{t("Notifications", "通知")}</h2><span>{t(`${unread} unread`, `未読${unread}件`)}</span></div>
        <button type="button" className="text-button" disabled={!unread} onClick={() => void onReadAll()}><CheckCheck size={14} />{t("Mark all read", "すべて既読")}</button>
      </header>
      <div className="notification-popover-list">
        {correlationMessage && <p className="notification-correlation-status" role="status">{correlationMessage}</p>}
        {orderedNotices.map((notice) => {
          const read = !!notice.read_at;
          const word = stillWaits(notice) || noticeWord(notice, t);
          const thread = notice.session ? threadTitle?.(notice.session) || "" : "";
          const done = NOTICE_WORDS[notice.type] === "completed";
          const message = notice.type === "run.interrupted" ? t("The run stopped before its result was saved. Check the thread before sending similar work; CreateCode will not resend it automatically.", "結果を保存する前に実行が止まりました。同じ作業を送る前にスレッドを確認してください。CreateCode は自動で再送しません。") : done && thread ? "" : notice.payload;
          const canCorrelate = notice.category === "run_failure" && !!notice.incident_id?.trim() && Number.isSafeInteger(notice.opened_at) && (notice.opened_at ?? 0) > 0 && !!notice.session;
          const selectedSource = correlationSource?.id === notice.id;
          const compatible = !!correlationSource && canCorrelate && correlationSource.session === notice.session && correlationSource.incident_id !== notice.incident_id;
          const actionLabel = correlationSource
            ? selectedSource
              ? t("Cancel linking", "関連付けをキャンセル")
              : notice.correlation_id
                ? t("Add to recurrence", "再発グループに追加")
                : t("Link these failures", "この失敗を関連付け")
            : notice.correlation_id
              ? t("Unlink this incident", "このインシデントの関連付けを解除")
              : t("Link as a recurrence", "再発として関連付け");
          const actionAriaLabel = correlationSource
            ? selectedSource
              ? t("Cancel incident linking", "インシデントの関連付けをキャンセル")
              : t("Link incident recurrence", "インシデントを再発として関連付け")
            : notice.correlation_id
              ? t("Unlink incident recurrence", "インシデントの再発関連付けを解除")
              : t("Select incident for recurrence linking", "再発関連付けするインシデントを選択");
          return <div className="notification-popover-row" data-notice-id={notice.id} key={notice.id}>
            <button
              type="button"
              className="notification-popover-item"
              data-unread={!read || undefined}
              disabled={!notice.session && read}
              aria-label={[thread, word, read ? t("read", "既読") : t("unread", "未読")].filter(Boolean).join(t(", ", "、"))}
              onClick={() => { setOpen(false); void onReadNotice(notice); }}
            >
              <span className="notification-popover-dot" aria-hidden="true" />
              <span className="notification-popover-copy">
                <strong title={thread || undefined}>{thread || word}</strong>
                <small>{thread ? `${word} · ` : ""}{displayDate(notice.created_at)} · {read ? t("Read", "既読") : t("Unread", "未読")}</small>
                {message && <span className="notification-popover-message" title={message}>{message}</span>}
              </span>
            </button>
            {canCorrelate && <button
              type="button"
              className="notification-correlation-action"
              disabled={!!correlationSource && !selectedSource && !compatible}
              title={correlationSource && !selectedSource && !compatible ? t("Only a different incident in the same thread can be linked", "同じスレッド内の別インシデントだけ関連付けできます") : actionLabel}
              aria-label={actionAriaLabel}
              onClick={() => { void handleCorrelation(notice); }}
            >
              {correlationSource ? selectedSource ? <X size={13} /> : <Link2 size={13} /> : notice.correlation_id ? <Unlink size={13} /> : <Link2 size={13} />}
              <span>{actionLabel}</span>
            </button>}
          </div>;
        })}
        {!orderedNotices.length && <p className="notification-popover-empty">{t("No notifications yet.", "通知はまだありません。")}</p>}
      </div>
    </section>;

  return <>
    <div ref={anchor} className="notification-anchor">
    <button
      ref={trigger}
      type="button"
      className="icon header-notifications"
      aria-label={unread ? t(`Notifications, ${unread} unread`, `通知、未読${unread}件`) : t("Notifications", "通知")}
      aria-expanded={open}
      aria-controls="notification-popover"
      title={unread ? t(`Notifications, ${unread} unread`, `通知、未読${unread}件`) : t("Notifications", "通知")}
      onClick={() => setOpen((value) => !value)}
    >
      <Bell size={16} />{unread > 0 && <span className="notification-indicator" />}
    </button>
    </div>
    {popover && typeof document !== "undefined" && createPortal(popover, document.body)}
  </>;
}
