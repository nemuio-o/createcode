import { useEffect, useId, useRef, useState } from "react";
import { Lock } from "lucide-react";
import { useI18n } from "../../i18n";

/** The composer's "model fixed by server" mark: a short label (a lock alone in
 *  narrow windows) that opens its explanation on click, so it also works on
 *  touch, where a title tooltip never shows. Escape or a click elsewhere closes it. */
export function ModelOverrideNote({ explanation }: { explanation: string }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLSpanElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const popoverId = useId();
  useEffect(() => {
    if (!open) return;
    const onPointer = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setOpen(false);
      buttonRef.current?.focus();
    };
    document.addEventListener("pointerdown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);
  return (
    <span className="composer-override" ref={rootRef}>
      <button
        ref={buttonRef}
        type="button"
        className="composer-override-note"
        aria-expanded={open}
        aria-controls={open ? popoverId : undefined}
        onClick={() => setOpen((value) => !value)}
      >
        <Lock size={12} aria-hidden="true" />
        <span className="composer-override-label">{t("Model fixed by server", "サーバー指定のモデル")}</span>
      </button>
      {open && <p id={popoverId} className="composer-override-popover" role="note">{explanation}</p>}
    </span>
  );
}
