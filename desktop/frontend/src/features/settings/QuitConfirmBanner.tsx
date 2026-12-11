import { useEffect, useId, useRef } from "react";
import { useI18n } from "../../i18n";

export type QuitConfirmBannerProps = {
  activeRuns: number;
  onQuit: () => void;
  onCancel: () => void;
};

/**
 * Inline confirmation shown when the shell asked to quit while Runs are still
 * working. No window.confirm: it is part of the page, focuses the safe choice,
 * and Escape cancels.
 */
export function QuitConfirmBanner({ activeRuns, onQuit, onCancel }: QuitConfirmBannerProps) {
  const { t } = useI18n();
  const titleId = useId();
  const descriptionId = useId();
  const keepRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    keepRef.current?.focus();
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

  const message = activeRuns === 1
    ? t("1 Run still working will stop.", "実行中のRun 1件が停止します。")
    : t(`${activeRuns} Runs still working will stop.`, `実行中のRun ${activeRuns}件が停止します。`);

  return (
    <div
      className="quit-confirm"
      role="alertdialog"
      aria-modal="false"
      aria-labelledby={titleId}
      aria-describedby={descriptionId}
    >
      <p className="quit-confirm-title" id={titleId}>{t("Quit CreateCode?", "CreateCodeを終了しますか？")}</p>
      <p className="quit-confirm-text" id={descriptionId}>{message}</p>
      <div className="quit-confirm-actions">
        <button type="button" className="danger" onClick={onQuit}>{t("Quit anyway", "終了する")}</button>
        <button type="button" ref={keepRef} onClick={onCancel}>{t("Keep CreateCode open", "CreateCodeを開いたままにする")}</button>
      </div>
    </div>
  );
}
