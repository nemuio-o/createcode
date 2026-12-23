import { useEffect, useRef } from "react";

export const DOUBLE_ESCAPE_MS = 500;

export type EscapeAction = "stop" | "rewind" | "none";

export function escapeAction(input: { now: number; lastIdlePress: number; running: boolean }): EscapeAction {
  if (input.running) return "stop";
  if (input.lastIdlePress > 0 && input.now - input.lastIdlePress <= DOUBLE_ESCAPE_MS) return "rewind";
  return "none";
}

/** A question that Escape answers with "no": whatever lies behind it must not react to the same key. */
export function questionOpen(doc: Document): boolean {
  return !!doc.querySelector('[role="alertdialog"]');
}

export function escapeOwnedElsewhere(doc: Document): boolean {
  return questionOpen(doc) || !!doc.querySelector(
    'dialog[open], [role="dialog"], [role="menu"], [role="listbox"], .rewind-preview, .rewind-picker, .fork-confirm, .regenerate-confirm, .composer-override-popover, .task-starter-options',
  );
}

export function escapeTargetAllowed(target: EventTarget | null): boolean {
  if (!(target instanceof Element) || target === document.body || target === document.documentElement) return true;
  const editable = target.closest('input, textarea, select, [contenteditable="true"], [role="textbox"]');
  if (editable) return editable.matches(".composer textarea");
  return !target.closest(".workspace");
}

export function useEscapeControls(options: {
  enabled: boolean;
  running: boolean;
  onStop: () => void;
  onRewind: () => void;
}) {
  const latest = useRef(options);
  latest.current = options;
  const lastIdlePress = useRef(0);
  useEffect(() => {
    if (!options.enabled) return;

    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || event.isComposing) return;
      if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return;
      if (escapeOwnedElsewhere(document) || !escapeTargetAllowed(event.target)) {
        lastIdlePress.current = 0;
        return;
      }
      const now = Date.now();
      const action = escapeAction({ now, lastIdlePress: lastIdlePress.current, running: latest.current.running });
      if (action === "stop") {
        lastIdlePress.current = 0;
        event.preventDefault();
        latest.current.onStop();
        return;
      }
      if (action === "rewind") {
        lastIdlePress.current = 0;
        event.preventDefault();
        latest.current.onRewind();
        return;
      }
      lastIdlePress.current = now;
    };
    document.addEventListener("keydown", onKey, true);
    return () => document.removeEventListener("keydown", onKey, true);
  }, [options.enabled]);
}

