export const ZOOM_MIN = 70;
export const ZOOM_MAX = 160;
export const ZOOM_STEP = 10;
export const ZOOM_DEFAULT = 100;

const STORAGE_KEY = "createcode.zoom.v1";

export function snapZoom(value: number): number {
  if (!Number.isFinite(value)) return ZOOM_DEFAULT;
  const stepped = Math.round(value / ZOOM_STEP) * ZOOM_STEP;
  return Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, stepped));
}

export const zoomIn = (current: number) => snapZoom(snapZoom(current) + ZOOM_STEP);
export const zoomOut = (current: number) => snapZoom(snapZoom(current) - ZOOM_STEP);

export function loadZoom(): number {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw === null ? ZOOM_DEFAULT : snapZoom(Number(raw));
  } catch {
    return ZOOM_DEFAULT;
  }
}

export function saveZoom(value: number): void {
  try {
    localStorage.setItem(STORAGE_KEY, String(snapZoom(value)));
  } catch {

  }
}

export function applyZoom(value: number): void {
  if (typeof document === "undefined") return;
  document.documentElement.style.setProperty("--app-zoom", String(snapZoom(value) / 100));
}

export const zoomPercent = (value: number) => `${snapZoom(value)}%`;

