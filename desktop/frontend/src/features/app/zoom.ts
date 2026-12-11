/**
 * UI zoom (Ctrl+= / Ctrl+- / Ctrl+0). The level is stored in localStorage and
 * applied as a CSS `zoom` factor through the `--app-zoom` custom property. The
 * helpers stay free of app imports so they can be tested with plain Node.
 */
export const ZOOM_MIN = 70;
export const ZOOM_MAX = 160;
export const ZOOM_STEP = 10;
export const ZOOM_DEFAULT = 100;

const STORAGE_KEY = "createcode.zoom.v1";

/** Rounds to the nearest 10% step and keeps the level within 70-160. */
export function snapZoom(value: number): number {
  if (!Number.isFinite(value)) return ZOOM_DEFAULT;
  const stepped = Math.round(value / ZOOM_STEP) * ZOOM_STEP;
  return Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, stepped));
}

export const zoomIn = (current: number) => snapZoom(snapZoom(current) + ZOOM_STEP);
export const zoomOut = (current: number) => snapZoom(snapZoom(current) - ZOOM_STEP);

/** Reads the saved level; a private window or bad value falls back to 100%. */
export function loadZoom(): number {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw === null ? ZOOM_DEFAULT : snapZoom(Number(raw));
  } catch {
    return ZOOM_DEFAULT;
  }
}

/** Persists the level; storage failures never block applying it this visit. */
export function saveZoom(value: number): void {
  try {
    localStorage.setItem(STORAGE_KEY, String(snapZoom(value)));
  } catch {
    /* Private windows may refuse storage; the level still applies. */
  }
}

/** Writes the CSS factor consumed by `.app-shell`; 100% becomes 1. */
export function applyZoom(value: number): void {
  if (typeof document === "undefined") return;
  document.documentElement.style.setProperty("--app-zoom", String(snapZoom(value) / 100));
}

export const zoomPercent = (value: number) => `${snapZoom(value)}%`;
