import assert from "node:assert/strict";
import test from "node:test";
import {
  closePanel,
  closedFixedPanels,
  closedOptionalPanels,
  closedPanelsForMenu,
  DEFAULT_PANELS,
  FIXED_PANELS,
  isValidPanel,
  movePanel,
  movePanelTo,
  normalizePanels,
  OPTIONAL_PANELS,
} from "./workspaceTabs.ts";

test("normalizePanels keeps a saved order and an empty list, and drops invalid entries", () => {
  assert.deepEqual(normalizePanels(["Git", "Files", "Editor:a.ts", "Diff:x.ts"]), [
    "Git",
    "Files",
    "Editor:a.ts",
    "Diff:x.ts",
  ]);
  assert.deepEqual(normalizePanels([]), []);
  assert.deepEqual(normalizePanels(["Files", "Files", "Bogus", 7, null]), ["Files"]);
  assert.deepEqual(normalizePanels(undefined), [...DEFAULT_PANELS]);
  assert.deepEqual(normalizePanels("Files"), [...DEFAULT_PANELS]);
  assert.deepEqual(normalizePanels({ panels: ["Git"] }), [...DEFAULT_PANELS]);
});

test("the optional panes are valid tab ids but never part of the default layout", () => {
  for (const panel of OPTIONAL_PANELS) {
    assert.equal(isValidPanel(panel), true, `${panel} should be valid`);
    assert.equal(DEFAULT_PANELS.includes(panel), false, `${panel} should not open by default`);
  }
  assert.deepEqual(normalizePanels(["GitHub", "Worktrees", "Workflows"]), [
    "GitHub",
    "Worktrees",
    "Workflows",
  ]);
  assert.equal(isValidPanel("GitHubx"), false);
});

test("closePanel selects the neighbour tab and reports an empty next panel", () => {
  const middle = closePanel(["Files", "Shell", "Git"], "Shell");
  assert.deepEqual(middle.panels, ["Files", "Git"]);
  assert.equal(middle.next, "Git");

  const last = closePanel(["Files", "Shell"], "Shell");
  assert.deepEqual(last.panels, ["Files"]);
  assert.equal(last.next, "Files");

  const empty = closePanel(["Git"], "Git");
  assert.deepEqual(empty.panels, []);
  assert.equal(empty.next, "");

  const missing = ["Files"];
  assert.deepEqual(closePanel(missing, "Git"), { panels: missing, next: "" });
});

test("optional panes close like any other tab", () => {
  const result = closePanel(["Files", "GitHub", "Worktrees"], "GitHub");
  assert.deepEqual(result.panels, ["Files", "Worktrees"]);
  assert.equal(result.next, "Worktrees");
});

test("movePanel clamps, ignores unknown ids and keeps other panels in order", () => {
  assert.deepEqual(movePanel(["Files", "Shell", "Git"], "Git", -1), ["Files", "Git", "Shell"]);
  assert.deepEqual(movePanel(["Files", "Shell", "Git"], "Files", 1), ["Shell", "Files", "Git"]);
  const panels = ["Files", "Shell"];
  assert.equal(movePanel(panels, "Files", -1), panels);
  assert.equal(movePanel(panels, "Git", 1), panels);
  assert.equal(movePanel(panels, "Files", 0), panels);
});

test("movePanelTo drops a tab after or before its target and ignores no-ops", () => {
  const panels = ["Files", "Shell", "Git", "Diff:*"];
  assert.deepEqual(movePanelTo(panels, "Files", "Git"), ["Shell", "Git", "Files", "Diff:*"]);
  assert.deepEqual(movePanelTo(panels, "Diff:*", "Shell"), ["Files", "Diff:*", "Shell", "Git"]);
  assert.equal(movePanelTo(panels, "Files", "Files"), panels);
  assert.equal(movePanelTo(panels, "Missing", "Git"), panels);
  assert.equal(movePanelTo(panels, "Files", "Missing"), panels);
});

test("closedFixedPanels lists only fixed panels that are not open", () => {
  assert.deepEqual(closedFixedPanels([...FIXED_PANELS]), []);
  assert.deepEqual(closedFixedPanels(["Files"]), ["Shell", "Git", "Diff:*"]);
  assert.deepEqual(closedFixedPanels([]), [...FIXED_PANELS]);
  assert.deepEqual(closedFixedPanels(["Editor:a.ts"]), [...FIXED_PANELS]);
});

test("closedOptionalPanels and the menu combine fixed and optional panes", () => {
  assert.deepEqual(closedOptionalPanels([...FIXED_PANELS]), [...OPTIONAL_PANELS]);
  assert.deepEqual(closedOptionalPanels(["GitHub"]), ["Worktrees", "Workflows"]);
  assert.deepEqual(
    closedPanelsForMenu(["Files", "Shell", "Git", "Diff:*", "GitHub"]),
    ["Worktrees", "Workflows"],
  );
  assert.deepEqual(closedPanelsForMenu([]), [...FIXED_PANELS, ...OPTIONAL_PANELS]);
});

test("nothing is open at first, and a layout nobody changed from the old default starts empty too", () => {
  assert.deepEqual(DEFAULT_PANELS, []);
  assert.deepEqual(normalizePanels(["Files", "Shell", "Git", "Diff:*"]), []);
  assert.deepEqual(normalizePanels(["Files", "Git", "Shell", "Diff:*"]), ["Files", "Git", "Shell", "Diff:*"], "a chosen order stays");
});

test("site tabs are kept, a new tab and an unsafe address are not", () => {
  assert.deepEqual(normalizePanels(["Site:https://example.com/", "New", "Site:javascript:alert(1)"]), ["Site:https://example.com/"]);
});
