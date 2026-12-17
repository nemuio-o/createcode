import assert from "node:assert/strict";
import test from "node:test";
import { clampCells, gridColumns, gridGap, gridRows, layoutGrid, MAX_WIDGETS, packCells, type GridItem, type GridLayout } from "./gridLayout";
import { DEFAULT_HOME, WIDGET_KINDS, widgetKind } from "./widgetKinds";

const item = (id: string, w: number, h: number, min = { w: 1, h: 1 }, max = { w: 6, h: 4 }): GridItem => ({ id, size: { w, h }, min, max });
const defaults: GridItem[] = DEFAULT_HOME.map((seed) => { const kind = widgetKind(seed.id)!; return { id: seed.id, size: seed.size, min: kind.min, max: kind.max }; });

const boardWidth = (columns: number) => columns * 112 + (columns - 1) * 12;
const boardHeight = (rows: number) => rows * 96 + (rows - 1) * 12;

function assertSound(layout: GridLayout, items: readonly GridItem[]) {
  const seen = new Set<string>();
  const taken = new Set<string>();
  for (const p of layout.placements) {
    assert.ok(p.column >= 0 && p.row >= 0 && p.column + p.columns <= layout.columns && p.row + p.rows <= layout.rows, `${p.id} stays inside the board`);
    for (let r = p.row; r < p.row + p.rows; r++) for (let c = p.column; c < p.column + p.columns; c++) {
      assert.ok(!taken.has(`${r}:${c}`), `${p.id} does not overlap another widget`);
      taken.add(`${r}:${c}`);
    }
    seen.add(p.id);
  }
  for (const id of layout.overflow) { assert.ok(!seen.has(id)); seen.add(id); }
  const order = [...layout.placements.map((p) => p.id), ...layout.overflow];
  assert.deepEqual(order, items.slice(0, MAX_WIDGETS).map((entry) => entry.id), "saved order: placed first, then the more row");
}

test("columns and rows follow the minimum cell of 112 x 96 with a 12px gap, at most 12 columns", () => {
  assert.equal(gridColumns(111), 1);
  assert.equal(gridColumns(boardWidth(8)), 8);
  assert.equal(gridColumns(5000), 12);
  assert.equal(gridRows(96), 1);
  assert.equal(gridRows(boardHeight(5)), 5);
  assert.equal(gridRows(0), 0);
});

test("the default nine pack exactly into 8 columns x 5 rows, as in the catalog", () => {
  const layout = layoutGrid(defaults, boardWidth(8), boardHeight(5));
  assertSound(layout, defaults);
  assert.equal(layout.columns, 8);
  assert.equal(layout.rows, 5);
  assert.deepEqual(layout.overflow, []);
  const at = Object.fromEntries(layout.placements.map((p) => [p.id, [p.column, p.row, p.columns, p.rows]]));
  assert.deepEqual(at, {
    approvals: [0, 0, 3, 2], "decision-wait": [3, 0, 2, 2], running: [5, 0, 3, 2],
    resume: [0, 2, 3, 2], "needs-check": [3, 2, 3, 2], projects: [6, 2, 2, 3],
    "uncommitted-files": [0, 4, 2, 1], todos: [2, 4, 2, 1], "failing-checks": [4, 4, 2, 1],
  });
  const cells = layout.placements.reduce((sum, p) => sum + p.columns * p.rows, 0);
  assert.equal(cells, 40, "every cell is used");
});

test("a wider board keeps order and sizes and leaves the spare columns empty on the right", () => {
  const layout = layoutGrid(defaults, boardWidth(10), boardHeight(5));
  assertSound(layout, defaults);
  assert.equal(layout.columns, 10);
  for (const p of layout.placements) {
    const seed = DEFAULT_HOME.find((entry) => entry.id === p.id)!;
    assert.deepEqual([p.columns, p.rows], [seed.size.w, seed.size.h], `${p.id} is not stretched`);
  }
});

test("dense first-fit puts a later small item into an earlier hole", () => {
  const placements = packCells([{ id: "a", size: { w: 2, h: 2 } }, { id: "b", size: { w: 3, h: 1 } }, { id: "c", size: { w: 1, h: 1 } }], 4, 3)!;
  assert.deepEqual(placements.map((p) => [p.id, p.column, p.row]), [["a", 0, 0], ["b", 0, 2], ["c", 2, 0]]);
  assert.equal(packCells([{ id: "a", size: { w: 2, h: 4 } }], 4, 3), null);
});

test("when items do not fit, the last ones shrink toward their minimum (height first), then the last moves to the more row", () => {
  const items = [item("a", 4, 2), item("b", 4, 2, { w: 2, h: 1 })];
  const shrunk = layoutGrid(items, boardWidth(4), boardHeight(3));
  assertSound(shrunk, items);
  assert.deepEqual(shrunk.overflow, []);
  assert.deepEqual(shrunk.placements.map((p) => [p.id, p.columns, p.rows]), [["a", 4, 2], ["b", 4, 1]], "b loses a row before any width");

  const tight = [item("a", 4, 3, { w: 4, h: 2 }), item("b", 2, 2, { w: 2, h: 2 })];
  const moved = layoutGrid(tight, boardWidth(4), boardHeight(3));
  assertSound(moved, tight);
  assert.deepEqual(moved.overflow, ["b"]);
  assert.deepEqual(moved.placements.map((p) => [p.id, p.columns, p.rows]), [["a", 4, 2]], "with a more row the board loses a row, so a shrinks to fit");
});

test("widths are clamped to the board's columns and to the kind's maximum", () => {
  const layout = layoutGrid([item("wide", 6, 1), item("big", 9, 9)], boardWidth(4), boardHeight(4));
  assert.deepEqual(layout.placements.map((p) => [p.id, p.columns, p.rows]), [["wide", 4, 1], ["big", 4, 3]]);
  assert.deepEqual(clampCells({ w: 0, h: 9 }, { w: 2, h: 1 }, { w: 4, h: 2 }), { w: 2, h: 2 });
  assert.deepEqual(clampCells({ w: 5, h: 1 }, { w: 2, h: 1 }, { w: 6, h: 2 }, 3), { w: 3, h: 1 });
});

test("on a phone-width board the defaults stay sound and every widget fits the narrow columns", () => {
  const width = 375;
  assert.equal(gridColumns(width), 3);
  const layout = layoutGrid(defaults, width, 640);
  assertSound(layout, defaults);
  for (const p of layout.placements) assert.ok(p.columns <= 3);
  assert.ok(layout.placements.length >= 1);
});

test("at most 12 widgets are laid out, and a zero-height board sends them all to the more row", () => {
  const many = Array.from({ length: 14 }, (_, index) => item(`w${index}`, 1, 1));
  const layout = layoutGrid(many, boardWidth(12), boardHeight(5));
  assert.equal(layout.placements.length + layout.overflow.length, MAX_WIDGETS);
  const empty = layoutGrid(defaults, boardWidth(8), 0);
  assert.equal(empty.placements.length, 0);
  assert.deepEqual(empty.overflow, defaults.map((entry) => entry.id));
});

test("every kind's default size lies within its min and max", () => {
  for (const kind of WIDGET_KINDS) {
    assert.ok(kind.min.w <= kind.size.w && kind.size.w <= kind.max.w && kind.min.h <= kind.size.h && kind.size.h <= kind.max.h, kind.id);
  }
  assert.equal(WIDGET_KINDS.length, 30);
});

test("a 1280x720 window with the sidebar open (board 1012px) has 8 columns", () => {
  assert.equal(gridColumns(1012), 8);
});

test("the gap opens up only where it costs no column and no row", () => {
  assert.equal(gridColumns(1012), 8);
  for (const [width, height] of [[1012, 660], [1012, 600], [700, 480], [1500, 900], [2200, 1300]]) {
    for (const foot of [0, 36]) {
      const gap = gridGap(width, height, foot);
      assert.ok(gap >= 12 && gap <= 24);
      assert.equal(gridColumns(width, gap), gridColumns(width));
      const rows = (space: number) => gridRows(foot ? height - foot - space : height, space);
      assert.equal(rows(gap), rows(12));
    }
  }
  assert.ok(gridGap(1012, 660) > 12, "a common window has room for more");
});

test("pinned items keep their cell; others fill the free space around them", () => {
  const items = [item("a", 2, 2), { ...item("b", 2, 1), at: { x: 4, y: 0 } }, item("c", 2, 1)];
  const layout = packCells(items, 6, 3)!;
  assert.deepEqual(layout.map((p) => [p.id, p.column, p.row]), [["a", 0, 0], ["b", 4, 0], ["c", 2, 0]]);
});

test("a pin that is off the board or taken falls back to the first free space", () => {
  const off = packCells([{ ...item("a", 2, 1), at: { x: 7, y: 0 } }], 6, 2)!;
  assert.deepEqual([off[0].column, off[0].row], [0, 0]);
  const clash = packCells([{ ...item("a", 2, 1), at: { x: 0, y: 0 } }, { ...item("b", 2, 1), at: { x: 1, y: 0 } }], 6, 2)!;
  assert.deepEqual(clash.map((p) => [p.id, p.column, p.row]), [["a", 0, 0], ["b", 2, 0]]);
});

test("the widget being moved is placed first and wins its cells", () => {
  const items = [{ ...item("a", 2, 1), at: { x: 0, y: 0 } }, { ...item("b", 2, 1), at: { x: 0, y: 0 } }];
  const width = 6 * 112 + 5 * 12;
  const layout = layoutGrid(items, width, 300, "b");
  assert.deepEqual(layout.placements.map((p) => [p.id, p.column, p.row]), [["a", 2, 0], ["b", 0, 0]]);
});
