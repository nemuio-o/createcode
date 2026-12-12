export const FOLD_MIN_LINES = 20;

export const FOLD_MIN_CHARS = 2000;

export type PasteFold = {

  token: string;

  text: string;

  lines: number;
};

export function pasteLineCount(text: string): number {
  return text.split("\n").length;
}

export function shouldFoldPaste(text: string): boolean {
  return pasteLineCount(text) > FOLD_MIN_LINES || text.length > FOLD_MIN_CHARS;
}

export const FOLD_TOKEN_LABEL = "Pasted text";

export function foldToken(number: number, lines: number): string {
  return `[${FOLD_TOKEN_LABEL} #${number} · ${lines} lines]`;
}

export function makeFold(number: number, text: string): PasteFold {
  const lines = pasteLineCount(text);
  return { token: foldToken(number, lines), text, lines };
}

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

export function isFoldCollapsed(value: string, fold: PasteFold): boolean {
  return value.includes(fold.token);
}

export function resolveFolds(value: string, folds: PasteFold[]): string {
  let result = value;

  const ordered = [...folds].sort((a, b) => b.token.length - a.token.length);
  for (const fold of ordered) {
    while (result.includes(fold.token)) result = result.replace(fold.token, fold.text);
  }
  return result;
}

export function pruneFolds(value: string, folds: PasteFold[]): PasteFold[] {
  return folds.filter((fold) => value.includes(fold.token) || value.includes(fold.text));
}

