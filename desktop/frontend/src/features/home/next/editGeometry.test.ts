import assert from "node:assert/strict";
import test from "node:test";
import { transformRect } from "./editGeometry";
import { widgetKind } from "./widgetKinds";

const approvals = widgetKind("approvals")!; // min 1x1, max 6x4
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
  assert.deepEqual(transformRect("nw", from, 1, 1, approvals, 8, 5), { x: 3, y: 2, w: 2, h: 1 });
});

test("corner drags stop at the kind's min and max and at the board edges", () => {
  assert.deepEqual(transformRect("nw", from, 5, 5, approvals, 8, 5), { x: 4, y: 2, w: 1, h: 1 });
  assert.deepEqual(transformRect("se", from, 9, 9, approvals, 8, 5), { x: 2, y: 1, w: 6, h: 4 });
  assert.deepEqual(transformRect("se", from, 9, 9, approvals, 4, 5), { x: 2, y: 1, w: 2, h: 4 });
  assert.deepEqual(transformRect("nw", from, -9, -9, approvals, 8, 5), { x: 0, y: 0, w: 5, h: 3 });
});
