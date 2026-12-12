import assert from "node:assert/strict";
import test from "node:test";
import {
  loadZoom,
  saveZoom,
  snapZoom,
  zoomIn,
  zoomOut,
  ZOOM_DEFAULT,
  ZOOM_MAX,
  ZOOM_MIN,
} from "./zoom.ts";

test("snapZoom clamps to 70-160 and rounds to the nearest 10% step", () => {
  assert.equal(snapZoom(0), ZOOM_MIN);
  assert.equal(snapZoom(1000), ZOOM_MAX);
  assert.equal(snapZoom(74), 70);
  assert.equal(snapZoom(76), 80);
  assert.equal(snapZoom(Number.NaN), ZOOM_DEFAULT);
});

test("zoomIn and zoomOut step by 10 and stop at the bounds", () => {
  assert.equal(zoomIn(100), 110);
  assert.equal(zoomOut(100), 90);
  assert.equal(zoomIn(160), 160);
  assert.equal(zoomOut(70), 70);
  assert.equal(zoomIn(155), 160);
});

test("loadZoom falls back to 100 without storage and saveZoom does not throw", () => {
  assert.equal(loadZoom(), ZOOM_DEFAULT);
  assert.doesNotThrow(() => saveZoom(130));
});
