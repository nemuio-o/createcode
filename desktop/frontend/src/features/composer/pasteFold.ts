/** Pure helpers for folding long pasted text in a composer.
 *
 *  A long paste is replaced by a short token in the draft, while the full text
 *  is kept beside it. Sending resolves every token back to its full text, so
 *  the submitted content is identical to an unfolded paste. */

/** A paste with more lines than this is folded. */
export const FOLD_MIN_LINES = 20;
/** A paste with more characters than this is folded. */
export const FOLD_MIN_CHARS = 2000;

export type PasteFold = {
  /** Short placeholder that stands in for the pasted text in the draft. */
  token: string;
  /** The full pasted text. */
  text: string;
  /** Number of lines in the pasted text. */
  lines: number;
};

/** Line count of a paste ("a\nb" is two lines). */
export function pasteLineCount(text: string): number {
  return text.split("\n").length;
}

/** Whether a plain-text paste is long enough to fold. */
export function shouldFoldPaste(text: string): boolean {
  return pasteLineCount(text) > FOLD_MIN_LINES || text.length > FOLD_MIN_CHARS;
}

/** Marker text inside a fold token. Kept in English and untranslated so the
 *  token in a saved draft still matches after a language switch. */
export const FOLD_TOKEN_LABEL = "Pasted text";

/** A short, readable token such as "[Pasted text #1 · 40 lines]". */
export function foldToken(number: number, lines: number): string {
  return `[${FOLD_TOKEN_LABEL} #${number} · ${lines} lines]`;
}

/** Builds a fold entry with a numbered token so tokens stay unique in a draft. */
export function makeFold(number: number, text: string): PasteFold {
  const lines = pasteLineCount(text);
  return { token: foldToken(number, lines), text, lines };
}

/** The smallest positive number not used by another fold in this draft. */
export function nextFoldNumber(folds: PasteFold[]): number {
  const used = new Set<number>();
  for (const fold of folds) {
    const match = /#(\d+)/.exec(fold.token);
    if (match) used.add(Number(match[1]));
  }
  let number = 1;
  while (used.has(number)) number++;
  return number;
}

/** Replaces [start, end) and reports where the caret should land. */
export function insertFragment(
  value: string,
  start: number,
  end: number,
  fragment: string,
): { value: string; caret: number } {
  const from = Math.max(0, Math.min(start, value.length));
  const to = Math.max(from, Math.min(end, value.length));
  return {
    value: value.slice(0, from) + fragment + value.slice(to),
    caret: from + fragment.length,
  };
}

/** Replaces a token with its full text. */
export function expandFold(
  value: string,
  fold: PasteFold,
): { value: string; caret: number; found: boolean } {
  const index = value.indexOf(fold.token);
  if (index < 0) return { value, caret: index, found: false };
  return {
    value: value.slice(0, index) + fold.text + value.slice(index + fold.token.length),
    caret: index + fold.text.length,
    found: true,
  };
}

/** Replaces the full text with its token again, when it is still contiguous. */
export function collapseFold(
  value: string,
  fold: PasteFold,
): { value: string; caret: number; found: boolean } {
  const index = value.indexOf(fold.text);
  if (index < 0) return { value, caret: index, found: false };
  return {
    value: value.slice(0, index) + fold.token + value.slice(index + fold.text.length),
    caret: index + fold.token.length,
    found: true,
  };
}

/** Removes a fold's token or text from the draft. */
export function removeFold(value: string, fold: PasteFold): { value: string; found: boolean } {
  for (const fragment of [fold.token, fold.text]) {
    const index = value.indexOf(fragment);
    if (index >= 0) {
      return {
        value: value.slice(0, index) + value.slice(index + fragment.length),
        found: true,
      };
    }
  }
  return { value, found: false };
}

/** Whether the draft still shows this fold's token. */
export function isFoldCollapsed(value: string, fold: PasteFold): boolean {
  return value.includes(fold.token);
}

/** Replaces every fold token still present with its full text. */
export function resolveFolds(value: string, folds: PasteFold[]): string {
  let result = value;
  // Longest token first so one token can never match inside another.
  const ordered = [...folds].sort((a, b) => b.token.length - a.token.length);
  for (const fold of ordered) {
    while (result.includes(fold.token)) result = result.replace(fold.token, fold.text);
  }
  return result;
}

/** Drops folds whose token and text are both gone (edited away by the user). */
export function pruneFolds(value: string, folds: PasteFold[]): PasteFold[] {
  return folds.filter((fold) => value.includes(fold.token) || value.includes(fold.text));
}
