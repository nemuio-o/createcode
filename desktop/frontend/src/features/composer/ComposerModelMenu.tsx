import { useEffect, useId, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { ChevronDown } from "lucide-react";
import { useI18n } from "../../i18n";

type Props = {
  label: string;
  disabled?: boolean;
  children: ReactNode;
};

export function ComposerModelMenu({ label, disabled = false, children }: Props) {
  const { t } = useI18n();
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const [open, setOpen] = useState(false);
  const [placement, setPlacement] = useState<{ left: number; bottom: number; maxHeight: number } | null>(null);
  const popoverId = useId();

  useEffect(() => {
    if (!open) return;
    const updatePlacement = () => {
      const rect = triggerRef.current?.getBoundingClientRect();
      if (!rect) return;
      const width = Math.min(320, window.innerWidth - 16);
      setPlacement({
        left: Math.max(8, Math.min(rect.left, window.innerWidth - width - 8)),
        bottom: Math.max(8, window.innerHeight - rect.top + 6),
        maxHeight: Math.max(120, Math.min(rect.top - 12, window.innerHeight - 16)),
      });
    };
    updatePlacement();
    window.addEventListener("resize", updatePlacement);
    window.addEventListener("scroll", updatePlacement, true);
    const dismiss = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!triggerRef.current?.contains(target) && !popoverRef.current?.contains(target)) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setOpen(false);
      triggerRef.current?.focus();
    };
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("resize", updatePlacement);
      window.removeEventListener("scroll", updatePlacement, true);
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  useEffect(() => {
    if (!open || !placement) return;
    popoverRef.current?.querySelector<HTMLElement>("select, button, input, [tabindex]")?.focus();
  }, [open, placement]);

  return (
    <div className="composer-model-menu">
      <button
        ref={triggerRef}
        type="button"
        className="composer-model-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={popoverId}
        disabled={disabled}
        onClick={() => setOpen((value) => !value)}
      >
        <span>{label}</span>
        <ChevronDown size={12} aria-hidden="true" />
      </button>
      {open && placement && createPortal(
        <div
          id={popoverId}
          ref={popoverRef}
          className="composer-model-popover"
          role="dialog"
          aria-label={t("Model and effort", "モデルと思考量")}
          style={{ left: placement.left, bottom: placement.bottom, maxHeight: placement.maxHeight }}
          onClick={(event) => {
            // A button inside (such as the model search) opens something else, so close this first.
            if ((event.target as HTMLElement).closest("button")) setOpen(false);
          }}
        >
          {children}
        </div>,
        document.body,
      )}
    </div>
  );
}
