import { useEffect, useRef, type ReactNode } from "react";
import { useBackdropPress } from "../app/useBackdropPress";

/**
 * The dialogs that start at the message box: schedules, agent team, file triggers. A native modal dialog covers the whole
 * window, holds the focus and closes with Escape. While locked, nothing but its own buttons closes it.
 */
export function PromptDialog({ className, labelledBy, locked = false, onClose, children }: {
  className: string;
  labelledBy: string;
  locked?: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const show = () => {
    const node = ref.current;
    if (!node || node.open) return;
    if (typeof node.showModal === "function") node.showModal(); else node.setAttribute("open", "");
  };
  useEffect(() => {
    const node = ref.current;
    const composer = node?.closest(".composer-area");
    show();
    return () => {
      if (node?.open && typeof node.close === "function") node.close();
      // The menu item that opened it is gone by now, so the focus goes back to the message box.
      if (!document.activeElement || document.activeElement === document.body) composer?.querySelector<HTMLElement>(".composer-row > textarea")?.focus();
    };
  }, []);
  // A press outside is a shortcut for Escape and the close button, not a control of its own.
  useBackdropPress(ref, () => { if (!locked) onClose(); });

  return <dialog
    ref={ref}
    className="prompt-dialog-layer"
    aria-labelledby={labelledBy}
    onCancel={(event) => {
      if (event.target !== event.currentTarget) return;
      event.preventDefault();
      if (!locked) onClose();
    }}
    // The browser closes it on a second Escape even when the first one was refused.
    onClose={(event) => {
      if (event.target !== event.currentTarget || event.currentTarget.open) return;
      if (locked) show(); else onClose();
    }}
  >
    <section className={className}>{children}</section>
  </dialog>;
}
