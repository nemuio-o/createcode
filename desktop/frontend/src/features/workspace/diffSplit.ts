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

export const SPLIT_DIFF_MIN_WIDTH = 760;

