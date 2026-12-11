import { useEffect, useState } from "react";

/**
 * Work that finishes within this many milliseconds shows no spinner
 * (DESIGN: no spinner for anything under 400ms), so fast actions do not flash.
 */
export const SPINNER_DELAY_MS = 400;

/**
 * True only once `active` has stayed true for `delay` ms. It turns false as soon
 * as `active` does, so a spinner never outlives the work it stands for.
 */
export function useDelayedFlag(active: boolean, delay = SPINNER_DELAY_MS): boolean {
  const [shown, setShown] = useState(false);
  useEffect(() => {
    if (!active) {
      setShown(false);
      return;
    }
    const timer = setTimeout(() => setShown(true), delay);
    return () => clearTimeout(timer);
  }, [active, delay]);
  return active && shown;
}
