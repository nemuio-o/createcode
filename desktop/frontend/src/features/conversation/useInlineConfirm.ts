import { useEffect, useRef } from "react";

/** The button whose place a question takes. After `back()` the focus is on the button again. */
export function useOpener(replaced: boolean) {
  const opener = useRef<HTMLButtonElement>(null);
  const returning = useRef(false);
  useEffect(() => {
    if (replaced) return;
    if (returning.current) opener.current?.focus();
    returning.current = false;
  }, [replaced]);
  return { opener, back: () => { returning.current = true; } };
}

/** While `active`, Escape cancels wherever the focus is. */
export function useEscapeCancels(active: boolean, onCancel: () => void) {
  const latest = useRef(onCancel);
  latest.current = onCancel;
  useEffect(() => {
    if (!active) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || event.isComposing) return;
      event.preventDefault();
      latest.current();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [active]);
}

/** A question in place: the focus starts on the button that keeps things as they are, and Escape cancels. */
export function useInlineConfirm(asking: boolean, onCancel: () => void) {
  const keep = useRef<HTMLButtonElement>(null);
  useEffect(() => { if (asking) keep.current?.focus(); }, [asking]);
  useEscapeCancels(asking, onCancel);
  return keep;
}
