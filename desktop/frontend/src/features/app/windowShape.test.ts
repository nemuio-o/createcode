import assert from "node:assert/strict";
import test from "node:test";
import { markRootShape, windowShapeFor } from "./windowShape";

// The reference windows of the screen-size plan (2-2) and what each should get.
const cases: Array<[string, number, number, string, string]> = [
  ["phone", 390, 844, "tall", "overlay"],
  ["FHD 150% third", 427, 672, "tall", "overlay"],
  ["FHD third", 640, 1032, "tall", "overlay"],
  ["WQHD third", 853, 1392, "tall", "rail"],
  ["FHD quarter", 960, 516, "wide", "rail"],
  ["FHD half", 960, 1032, "square", "rail"],
  ["WQHD half", 1280, 1392, "square", "full"],
  ["FHD two-thirds", 1280, 1032, "landscape", "full"],
  ["FHD full", 1920, 1032, "wide", "full"],
  ["WQHD full", 2560, 1392, "wide", "full"],
];

for (const [name, width, height, shape, navigation] of cases) {
  test(`${name} ${width}x${height} is ${shape} with a ${navigation} sidebar`, () => {
    const result = windowShapeFor(width, height);
    assert.equal(result.shape, shape);
    assert.equal(result.navigation, navigation);
    assert.equal(result.compact, navigation === "overlay");
  });
}

test("the borders sit between the ratio groups of real snapped windows", () => {
  assert.equal(windowShapeFor(779, 1000).shape, "tall");
  assert.equal(windowShapeFor(780, 1000).shape, "square");
  assert.equal(windowShapeFor(1080, 1000).shape, "landscape");
  assert.equal(windowShapeFor(1550, 1000).shape, "wide");
});

test("the app name leaves the title bar only below 600px", () => {
  assert.equal(windowShapeFor(599, 800).narrow, true);
  assert.equal(windowShapeFor(600, 800).narrow, false);
});

test("the work pane sits beside the conversation only in wide landscape windows", () => {
  assert.equal(windowShapeFor(1920, 1032).workPane, "beside");
  assert.equal(windowShapeFor(2560, 1392).workPane, "beside");
  assert.equal(windowShapeFor(1528, 900).workPane, "beside");
  assert.equal(windowShapeFor(1527, 900).workPane, "overlay");
  assert.equal(windowShapeFor(1280, 1032).workPane, "overlay");
  assert.equal(windowShapeFor(960, 516).workPane, "overlay");
  // Wide enough, but a tall window stacks things instead of placing them side by side.
  assert.equal(windowShapeFor(1600, 1700).workPane, "overlay");
});

test("the shape is copied to <html> for portal dialogs and the tokens", () => {
  const root = { dataset: {} as Record<string, string> } as unknown as HTMLElement;
  markRootShape(windowShapeFor(375, 560), root);
  assert.deepEqual({ ...root.dataset }, { shape: root.dataset.shape, nav: "overlay", narrow: "", short: "" });
  markRootShape(windowShapeFor(1280, 720), root);
  assert.equal(root.dataset.nav, "full");
  assert.equal("narrow" in root.dataset, false);
  assert.equal("short" in root.dataset, false);
  assert.equal(windowShapeFor(800, 599).short, true);
  assert.equal(windowShapeFor(800, 600).short, false);
});
