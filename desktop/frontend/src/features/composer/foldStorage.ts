import type { PasteFold } from "./pasteFold";

const keyPrefix = "createcode.composer.folds.v1";

export function foldsStorageKey(scope: string): string {
  return `${keyPrefix}:${scope || "local"}`;
}

export function parseFolds(raw: string | null | undefined): PasteFold[] {
  if (!raw) return [];
  try {
    const value: unknown = JSON.parse(raw);
    if (!Array.isArray(value)) return [];
    const folds: PasteFold[] = [];
    for (const item of value) {
      if (!item || typeof item !== "object") continue;
      const record = item as Record<string, unknown>;
      if (typeof record.token !== "string" || !record.token) continue;
      if (typeof record.text !== "string") continue;
      if (typeof record.lines !== "number" || !Number.isFinite(record.lines)) continue;
      folds.push({ token: record.token, text: record.text, lines: record.lines });
    }
    return folds;
  } catch {
    return [];
  }
}

export function loadFolds(key: string): PasteFold[] {
  try {
    return parseFolds(localStorage.getItem(key));
  } catch {
    return [];
  }
}

export function saveFolds(key: string, folds: PasteFold[]): boolean {
  try {
    if (folds.length) localStorage.setItem(key, JSON.stringify(folds));
    else localStorage.removeItem(key);
    return true;
  } catch {
    return false;
  }
}

