// Side-by-side rows for a unified diff (screen-size plan 5-4): the old text on
// the left, the new text on the right. Unchanged lines sit on both sides; in a
// change block the removed and added lines are paired row by row; file and
// hunk headers span both sides.

export type SplitRow<L> =
  | { kind: "full"; line: L }
  | { kind: "pair"; left: L | null; right: L | null };

export function splitDiffRows<L extends { text: string; code: string; oldLine: number; newLine: number }>(lines: L[]): SplitRow<L>[] {
  const rows: SplitRow<L>[] = [];
  let removed: L[] = [];
  let added: L[] = [];
  const flush = () => {
    const count = Math.max(removed.length, added.length);
    for (let index = 0; index < count; index++) rows.push({ kind: "pair", left: removed[index] ?? null, right: added[index] ?? null });
    removed = [];
    added = [];
  };
  for (const line of lines) {
    const isContent = line.oldLine > 0 || line.newLine > 0;
    if (isContent && line.text.startsWith("-")) {
      // A removal after additions starts a new block.
      if (added.length) flush();
      removed.push(line);
    } else if (isContent && line.text.startsWith("+")) {
      added.push(line);
    } else {
      flush();
      rows.push(isContent ? { kind: "pair", left: line, right: line } : { kind: "full", line });
    }
  }
  flush();
  return rows;
}

/** The diff area must be this wide for the two sides to be readable (the work pane is 800 at most). */
export const SPLIT_DIFF_MIN_WIDTH = 760;
