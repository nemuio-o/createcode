import { useEffect, useRef } from "react";

/** Two Escape presses within this window count as a double press. */
export const DOUBLE_ESCAPE_MS = 500;

export type EscapeAction = "stop" | "rewind" | "none";

/**
 * Decides what a bare Escape does in a conversation.
 * - While a run is active, one press stops it (drafts and finished work stay).
 * - With no run active, a second press within DOUBLE_ESCAPE_MS opens rewind.
 * A press that stopped a run never arms the double press, so stopping and
 * rewinding are always two separate decisions.
 */
export function escapeAction(input: { now: number; lastIdlePress: number; running: boolean }): EscapeAction {
  if (input.running) return "stop";
  if (input.lastIdlePress > 0 && input.now - input.lastIdlePress <= DOUBLE_ESCAPE_MS) return "rewind";
  return "none";
}

/** Something else on screen owns Escape: a dialog, a menu, a listbox, or an open picker. */
export function escapeOwnedElsewhere(doc: Document): boolean {
  return !!doc.querySelector(
    'dialog[open], [role="dialog"][aria-modal="true"], [role="menu"], [role="listbox"], #conversation-options-popover, .rewind-preview, .rewind-picker',
  );
}

/**
 * Escape belongs to the conversation only when focus is on the page itself,
 * inside the conversation, or in the message composer. In any other field
 * (a question answer, goal fields, the work pane) it keeps its local meaning.
 */
export function escapeTargetAllowed(target: EventTarget | null): boolean {
  if (!(target instanceof Element) || target === document.body || target === document.documentElement) return true;
  const editable = target.closest('input, textarea, select, [contenteditable="true"], [role="textbox"]');
  if (editable) return editable.matches(".composer textarea");
  return !target.closest(".workspace");
}

/**
 * Wires Escape on the document for the open conversation. Handlers that run
 * earlier and call preventDefault (menus, suggestion lists, panes) win.
 */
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
    // Capture phase: decide before other handlers close their popovers, so an
    // Escape that closes something never arms the double press.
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
