/** Local persistence for folded pastes.
 *
 *  The draft text holds only a short token, so the fold's full text is kept
 *  beside it. Saving lets a New task draft recovered from encrypted storage
 *  resolve its token again after a restart. Storage is optional: when it is
 *  blocked the composer still folds and sends correctly in this session. */
import type { PasteFold } from "./pasteFold";

const keyPrefix = "createcode.composer.folds.v1";

/** A stable storage key for one composer ("server:session" or "new:id"). */
export function foldsStorageKey(scope: string): string {
  return `${keyPrefix}:${scope || "local"}`;
}

/** Parses saved folds, dropping anything that is not well shaped. */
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

/** The saved folds, or none when storage is unavailable. */
export function loadFolds(key: string): PasteFold[] {
  try {
    return parseFolds(localStorage.getItem(key));
  } catch {
    return [];
  }
}

/** Saves the folds; returns false when this device cannot persist them. */
export function saveFolds(key: string, folds: PasteFold[]): boolean {
  try {
    if (folds.length) localStorage.setItem(key, JSON.stringify(folds));
    else localStorage.removeItem(key);
    return true;
  } catch {
    return false;
  }
}
