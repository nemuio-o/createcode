import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_DETAILS, detailsPlacement, moveDetail, normalizeDetails, toggleDetail } from "./detailsModel.ts";

test("a missing or damaged preference falls back, an empty choice is kept", () => {
  assert.deepEqual(normalizeDetails(undefined), DEFAULT_DETAILS);
  assert.deepEqual(normalizeDetails([]), DEFAULT_DETAILS);
  assert.deepEqual(normalizeDetails({ place: "left", items: "goal", height: Number.NaN }), DEFAULT_DETAILS);
  assert.deepEqual(normalizeDetails({ place: "top", items: [], height: 95 }), { place: "top", items: [], height: 70 });
  assert.deepEqual(normalizeDetails({ place: "off", items: ["note", "bogus", "note", "goal", 3], height: 30 }), { place: "off", items: ["note", "goal"], height: 30 });
});

test("items are added at the end, removed, and moved within the list", () => {
  assert.deepEqual(toggleDetail(["goal"], "note"), ["goal", "note"]);
  assert.deepEqual(toggleDetail(["goal", "note"], "goal"), ["note"]);
  assert.deepEqual(moveDetail(["goal", "changes", "note"], "goal", 2), ["changes", "note", "goal"]);
  assert.deepEqual(moveDetail(["goal", "changes", "note"], "note", -4), ["note", "goal", "changes"]);
  assert.deepEqual(moveDetail(["goal"], "ci", 0), ["goal"]);
});

test("a low window shows the details as a tab, and hidden stays hidden", () => {
  assert.equal(detailsPlacement("top", 900), "top");
  assert.equal(detailsPlacement("top", 600), "tab");
  assert.equal(detailsPlacement("tab", 900), "tab");
  assert.equal(detailsPlacement("off", 600), "off");
});
