import assert from "node:assert/strict";
import test from "node:test";
import { splitDiffRows } from "./diffSplit";

type L = { text: string; code: string; oldLine: number; newLine: number };
const line = (text: string, oldLine: number, newLine: number): L => ({ text, code: text.slice(1), oldLine, newLine });

test("pairs removed and added lines and keeps unchanged lines on both sides", () => {
  const lines = [
    line("--- a/x.ts", 0, 0),
    line("+++ b/x.ts", 0, 0),
    line("@@ -1,4 +1,4 @@", 0, 0),
    line(" keep", 1, 1),
    line("-old one", 2, 0),
    line("-old two", 3, 0),
    line("+new one", 0, 2),
    line(" tail", 4, 3),
    line("+added only", 0, 4),
  ];
  const rows = splitDiffRows(lines);
  assert.deepEqual(rows.map((row) => row.kind === "full" ? `full ${row.line.text}` : `${row.left?.text ?? "∅"} | ${row.right?.text ?? "∅"}`), [
    "full --- a/x.ts",
    "full +++ b/x.ts",
    "full @@ -1,4 +1,4 @@",
    " keep |  keep",
    "-old one | +new one",
    "-old two | ∅",
    " tail |  tail",
    "∅ | +added only",
  ]);
});

test("a removal after an addition starts a new pair block", () => {
  const rows = splitDiffRows([line("+a", 0, 1), line("-b", 1, 0)]);
  assert.deepEqual(rows.map((row) => row.kind === "pair" ? [row.left?.text ?? null, row.right?.text ?? null] : null), [[null, "+a"], ["-b", null]]);
});
