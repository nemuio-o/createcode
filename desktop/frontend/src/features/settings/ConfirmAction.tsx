import { useEffect, useId, useRef } from "react";
import { useI18n } from "../../i18n";

/** The inline question asked before something is deleted. Focus starts on Cancel and returns to where it was. */
export function ConfirmAction({ message, confirmLabel, busy, className = "", onConfirm, onCancel }: {
  message: string;
  confirmLabel: string;
  busy: boolean;
  className?: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const labelId = useId();
  const cancelRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    cancelRef.current?.focus();
    return () => { if (before?.isConnected && (!document.activeElement || document.activeElement === document.body)) before.focus(); };
  }, []);
  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") {
        event.preventDefault();
        onCancel();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onCancel]);
  return (
    <div className={`session-management-confirm ${className}`.trim()} role="alertdialog" aria-modal="false" aria-labelledby={labelId}>
      <p id={labelId}>{message}</p>
      <div className="session-management-confirm-actions">
        <button type="button" className="danger" disabled={busy} onClick={onConfirm}>{confirmLabel}</button>
        <button type="button" ref={cancelRef} disabled={busy} onClick={onCancel}>{t("Cancel", "キャンセル")}</button>
      </div>
    </div>
  );
}
