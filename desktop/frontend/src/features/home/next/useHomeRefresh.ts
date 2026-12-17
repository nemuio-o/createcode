import { useEffect, useRef, useState } from "react";

/** How often Git, GitHub and the other read-on-demand widgets are read again while Home stays in view. */
export const REFRESH_EVERY_MS = 5 * 60_000;
/** Coming back to the window reads again only when the last read is older than this. */
export const REFRESH_STALE_MS = 30_000;

/**
 * A key that changes whenever the widgets that are not pushed by the server
 * should be read again: a run ended (it may have changed files or usage), the
 * window came back into view, or Home stayed in view for a while.
 */
export function useHomeRefresh(activeRuns: readonly string[]): [number, () => void] {
  const [key, setKey] = useState(0);
  const readAt = useRef(Date.now());
  const refresh = () => { readAt.current = Date.now(); setKey((value) => value + 1); };

  const signature = [...activeRuns].sort().join("\n");
  const before = useRef(signature);
  useEffect(() => {
    const still = new Set(signature.split("\n"));
    const ended = before.current.split("\n").some((id) => id && !still.has(id));
    before.current = signature;
    if (ended) refresh();
  }, [signature]);

  useEffect(() => {
    const readIfOlderThan = (age: number) => { if (!document.hidden && Date.now() - readAt.current >= age) refresh(); };
    const onReturn = () => readIfOlderThan(REFRESH_STALE_MS);
    const timer = window.setInterval(() => readIfOlderThan(REFRESH_EVERY_MS), REFRESH_STALE_MS);
    window.addEventListener("focus", onReturn);
    document.addEventListener("visibilitychange", onReturn);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener("focus", onReturn);
      document.removeEventListener("visibilitychange", onReturn);
    };
  }, []);
  return [key, refresh];
}
