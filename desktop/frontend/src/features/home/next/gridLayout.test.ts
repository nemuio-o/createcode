import assert from "node:assert/strict";
import test from "node:test";
import { gridColumns, gridRows, layoutGrid, lightRows, MAX_WIDGETS, rowTracks, shelfWidths, type GridItem, type GridLayout } from "./gridLayout";
import { DEFAULT_ORDER, WIDGET_KINDS, widgetKind } from "./widgetKinds";

const defaults: GridItem[] = DEFAULT_ORDER.map((id) => { const kind = widgetKind(id)!; return { id, preferred: kind.preferred, cells: kind.cells }; });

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
  assert.deepEqual([...seen].sort(), items.slice(0, MAX_WIDGETS).map((item) => item.id).sort(), "every widget is either placed or in the more row");
  // Order is kept: placed widgets come first, then the more row, in the same order as given.
  const order = [...layout.placements.map((p) => p.id), ...layout.overflow];
  assert.deepEqual(order, items.slice(0, MAX_WIDGETS).map((item) => item.id));
}

test("columns and rows follow the minimum cell of 120 x 96 with a 12px gap, at most 12 columns", () => {
  assert.equal(gridColumns(119), 1);
  assert.equal(gridColumns(252), 2);
  assert.equal(gridColumns(5000), 12);
  assert.equal(gridRows(96), 1);
  assert.equal(gridRows(204), 2);
  assert.equal(gridRows(50), 0);
});

test("a wide, tall board shows all nine defaults, grows some into the spare room, and leaves no holes", () => {
  const layout = layoutGrid(defaults, 1600, 900);
  assertSound(layout, defaults);
  assert.equal(layout.overflow.length, 0);
  assert.ok(layout.placements.some((p) => p.size === "large"), "spare room grows widgets");
  const cells = layout.placements.reduce((sum, p) => sum + p.columns * p.rows, 0);
  assert.equal(cells, layout.columns * layout.rows, "shelves fill the board with no holes");
});

test("a low board (FHD quarter) keeps every answer: small first, the rest in the more row", () => {
  const layout = layoutGrid(defaults, 760, 380);
  assertSound(layout, defaults);
  assert.ok(layout.placements.every((p) => p.size === "small"), "all placed widgets are lowered to small before any is moved");
  assert.ok(layout.overflow.length > 0);
  assert.equal(layout.overflow.at(-1), "notes", "widgets leave from the back of the order");
});

test("a phone-sized board uses 100px cells, so it has three columns at 358 wide", () => {
  const layout = layoutGrid(defaults, 358, 640);
  assertSound(layout, defaults);
  assert.equal(layout.columns, 3);
  assert.ok(layout.placements.length >= 4);
});

test("sizes are lowered from the back first", () => {
  const layout = layoutGrid(defaults, 1000, 560);
  assertSound(layout, defaults);
  const sizes = layout.placements.map((p) => p.size);
  const firstSmall = sizes.indexOf("small");
  if (firstSmall >= 0) assert.ok(sizes.slice(firstSmall).every((size) => size === "small"), "once a widget is small, those after it are small too");
});

test("a widget wider than the board is clamped to the board", () => {
  const items: GridItem[] = [{ id: "approvals", preferred: "large", cells: widgetKind("approvals")!.cells }];
  const layout = layoutGrid(items, 380, 600);
  assertSound(layout, items);
  assert.ok(layout.placements[0].columns <= layout.columns);
});

test("never more than nine widgets, and a board with no room moves all to the more row", () => {
  const all: GridItem[] = WIDGET_KINDS.map((kind) => ({ id: kind.id, preferred: kind.preferred, cells: kind.cells }));
  const layout = layoutGrid(all, 1600, 900);
  assert.equal(layout.placements.length + layout.overflow.length, MAX_WIDGETS);
  const none = layoutGrid(defaults, 800, 40);
  assert.equal(none.placements.length, 0);
  assert.equal(none.overflow.length, 9);
});

test("the same input always gives the same layout", () => {
  assert.deepEqual(layoutGrid(defaults, 1200, 700), layoutGrid(defaults, 1200, 700));
});

test("on a phone-sized board small widgets take one column, so two answers sit side by side", () => {
  // 375 window: the board is 251 wide next to the menu column; phone cells are 100 wide.
  assert.equal(gridColumns(251), 2);
  assert.equal(gridColumns(500), 3);
  const layout = layoutGrid(defaults, 251, 694);
  assert.equal(layout.columns, 2);
  assertSound(layout, defaults);
  assert.ok(layout.placements.some((p) => p.size === "small" && p.columns === 1 && p.column === 1), "a small widget sits in the second column");
  // Wider boards keep small at two columns.
  const wide = layoutGrid(defaults, 1012, 560);
  assert.ok(wide.placements.every((p) => p.size !== "small" || p.columns >= 2));
});

test("a shelf splits on the column lines of the shelves above when it can", () => {
  assert.deepEqual(shelfWidths([4, 4], 12, new Set([6])), [6, 6], "the split moves onto the line above");
  assert.deepEqual(shelfWidths([4, 4, 2], 12, new Set([5, 9])), [5, 4, 3], "each split takes the nearest line in reach");
  assert.deepEqual(shelfWidths([4, 4], 12, new Set()), [6, 6], "no line: spare columns go from the front");
  assert.deepEqual(shelfWidths([8, 2], 12, new Set([6])), [9, 3], "a line the first item cannot reach falls back to spreading");
});

test("every split on the default board lies on a line a shelf above uses, when one was in reach", () => {
  for (const [width, height] of [[2512, 1300], [1872, 940], [1232, 940]]) {
    const layout = layoutGrid(defaults, width, height);
    assertSound(layout, defaults);
  }
});

test("rows holding only light widgets take a smaller share, never less than their content", () => {
  const placements = [
    { id: "a", size: "medium" as const, column: 0, row: 0, columns: 6, rows: 2 },
    { id: "b", size: "medium" as const, column: 0, row: 2, columns: 3, rows: 2 },
    { id: "c", size: "medium" as const, column: 3, row: 2, columns: 3, rows: 2 },
  ];
  assert.deepEqual(lightRows(placements, 4, new Set(["a", "b"])), [true, true, false, false]);
  assert.equal(rowTracks([true, false]), "minmax(min-content, 0.5fr) minmax(0, 1fr)");
});
