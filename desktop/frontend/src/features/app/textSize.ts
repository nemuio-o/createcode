export const TEXT_SIZE_MIN = 90;
export const TEXT_SIZE_MAX = 130;
export const TEXT_SIZE_DEFAULT = 100;
export const TEXT_SIZE_CHOICES = [90, 100, 110, 120, 130] as const;

export const TEXT_SIZE_EVENT = "createcode:text-size";

const STORAGE_KEY = "createcode.textSize.v1";

export function snapTextSize(value: number): number {
  return Number.isFinite(value) && (TEXT_SIZE_CHOICES as readonly number[]).includes(value)
    ? value
    : TEXT_SIZE_DEFAULT;
}

export function loadTextSize(): number {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw === null ? TEXT_SIZE_DEFAULT : snapTextSize(Number(raw));
  } catch {
    return TEXT_SIZE_DEFAULT;
  }
}

export function saveTextSize(value: number): void {
  try {
    localStorage.setItem(STORAGE_KEY, String(snapTextSize(value)));
  } catch {

  }
}

export function applyTextSize(value: number): void {
  if (typeof document === "undefined") return;
  const scale = snapTextSize(value);
  document.documentElement.style.setProperty("--app-text-scale", String(scale / 100));
  document.documentElement.dataset.textSize = String(scale);
  if (typeof window !== "undefined") window.dispatchEvent(new Event(TEXT_SIZE_EVENT));
}

export const textSizePercent = (value: number) => `${snapTextSize(value)}%`;
