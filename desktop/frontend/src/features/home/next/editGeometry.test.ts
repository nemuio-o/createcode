import assert from "node:assert/strict";
import test from "node:test";
import { freeCells, nearestFree, pushAside, transformRect, type Rect } from "./editGeometry";
import { widgetKind } from "./widgetKinds";

const approvals = widgetKind("approvals")!; // min 3x2, max 6x4
const decisionWait = widgetKind("decision-wait")!; // min 1x1, max 6x4
const from = { x: 2, y: 1, w: 3, h: 2 };

test("moving keeps the size and stays on the board", () => {
  assert.deepEqual(transformRect("move", from, 1, 1, approvals, 8, 5), { x: 3, y: 2, w: 3, h: 2 });
  assert.deepEqual(transformRect("move", from, -9, -9, approvals, 8, 5), { x: 0, y: 0, w: 3, h: 2 });
  assert.deepEqual(transformRect("move", from, 9, 9, approvals, 8, 5), { x: 5, y: 3, w: 3, h: 2 });
});

test("each corner resizes with the opposite corner fixed", () => {
  assert.deepEqual(transformRect("se", from, 1, 1, approvals, 8, 5), { x: 2, y: 1, w: 4, h: 3 });
  assert.deepEqual(transformRect("nw", from, -1, -1, approvals, 8, 5), { x: 1, y: 0, w: 4, h: 3 });
  assert.deepEqual(transformRect("ne", from, 1, -1, approvals, 8, 5), { x: 2, y: 0, w: 4, h: 3 });
  assert.deepEqual(transformRect("sw", from, -2, 1, approvals, 8, 5), { x: 0, y: 1, w: 5, h: 3 });
  // Shrinking from the top-left moves the top-left edge in.
  assert.deepEqual(transformRect("nw", from, 1, 1, decisionWait, 8, 5), { x: 3, y: 2, w: 2, h: 1 });
});

test("corner drags stop at the kind's min and max and at the board edges", () => {
  assert.deepEqual(transformRect("nw", from, 5, 5, decisionWait, 8, 5), { x: 4, y: 2, w: 1, h: 1 });
  assert.deepEqual(transformRect("nw", from, 5, 5, approvals, 8, 5), from, "a list never gets narrower than its names can be read");
  assert.deepEqual(transformRect("se", from, 9, 9, approvals, 8, 5), { x: 2, y: 1, w: 6, h: 4 });
  assert.deepEqual(transformRect("se", from, 9, 9, decisionWait, 4, 5), { x: 2, y: 1, w: 2, h: 4 });
  assert.deepEqual(transformRect("nw", from, -9, -9, approvals, 8, 5), { x: 0, y: 0, w: 5, h: 3 });
});

test("free cells are the ones no widget covers, in reading order", () => {
  assert.deepEqual(freeCells([{ x: 0, y: 0, w: 2, h: 1 }, { x: 1, y: 1, w: 1, h: 1 }], 3, 2), [{ x: 2, y: 0 }, { x: 0, y: 1 }, { x: 2, y: 1 }]);
});

const boardOf = (rects: Record<string, Rect>) => new Map(Object.entries(rects));
const plain = (result: ReturnType<typeof pushAside>) => ({ rects: Object.fromEntries(result.rects), shelved: result.shelved, swapped: result.swapped });

test("a move onto one widget of the same size swaps the two", () => {
  const board = boardOf({ a: { x: 0, y: 0, w: 2, h: 1 }, b: { x: 2, y: 0, w: 2, h: 1 }, c: { x: 4, y: 0, w: 3, h: 1 } });
  // One cell right is enough: the mover snaps onto b's cells and b takes a's.
  assert.deepEqual(plain(pushAside(board, "a", { x: 1, y: 0, w: 2, h: 1 }, 8, 3, board.get("a"))), {
    rects: { a: { x: 2, y: 0, w: 2, h: 1 }, b: { x: 0, y: 0, w: 2, h: 1 }, c: { x: 4, y: 0, w: 3, h: 1 } }, shelved: [], swapped: "b",
  });
});

test("a widget landed on is pushed straight down and pushes the one below it; others and gaps stay", () => {
  const board = boardOf({ a: { x: 0, y: 0, w: 2, h: 2 }, b: { x: 3, y: 0, w: 2, h: 1 }, c: { x: 3, y: 1, w: 2, h: 1 }, d: { x: 6, y: 0, w: 2, h: 1 } });
  const result = pushAside(board, "a", { x: 3, y: 0, w: 2, h: 2 }, 8, 5, board.get("a"));
  assert.deepEqual(plain(result), {
    rects: { a: { x: 3, y: 0, w: 2, h: 2 }, b: { x: 3, y: 2, w: 2, h: 1 }, c: { x: 3, y: 3, w: 2, h: 1 }, d: { x: 6, y: 0, w: 2, h: 1 } }, shelved: [], swapped: undefined,
  });
});

test("a widget with no room below takes the nearest free spot, and with no spot at all goes to the shelf", () => {
  const board = boardOf({ a: { x: 0, y: 0, w: 2, h: 1 }, b: { x: 0, y: 1, w: 3, h: 1 }, c: { x: 3, y: 0, w: 1, h: 2 } });
  // a grows to 2x2 over b; b cannot go down on a 2-row board, so it takes the free spot nearest its own.
  const near = pushAside(board, "a", { x: 0, y: 0, w: 2, h: 2 }, 8, 2);
  assert.deepEqual(near.rects.get("b"), { x: 4, y: 1, w: 3, h: 1 });
  assert.deepEqual(near.shelved, []);
  const full = pushAside(board, "a", { x: 0, y: 0, w: 2, h: 2 }, 4, 2);
  assert.deepEqual(full.shelved, ["b"]);
  assert.equal(full.rects.has("b"), false);
  assert.deepEqual(full.rects.get("c"), { x: 3, y: 0, w: 1, h: 2 });
});

test("nearestFree finds the closest free cell for a size, or none", () => {
  const taken = [{ x: 0, y: 0, w: 4, h: 1 }];
  assert.deepEqual(nearestFree(taken, { w: 2, h: 1 }, 4, 2), { x: 0, y: 1, w: 2, h: 1 });
  assert.deepEqual(nearestFree(taken, { w: 2, h: 1 }, 4, 2, { x: 3, y: 1 }), { x: 2, y: 1, w: 2, h: 1 });
  assert.equal(nearestFree(taken, { w: 2, h: 2 }, 4, 2), undefined);
});
