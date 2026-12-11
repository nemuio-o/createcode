import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";

/*
 * The settings screens in this folder must be reachable through the settings
 * dialog's search. That search matches a query against the category name, its
 * label, and its keyword list, all declared in App.tsx. This guards that wiring
 * for the phase-4 categories without mounting the whole App here.
 */

const HERE = dirname(fileURLToPath(import.meta.url));
const APP = readFileSync(resolve(HERE, "../../App.tsx"), "utf8");

const phase4Categories = ["Web search", "Editor and handover", "Memory and folder modes", "Desktop and power"];

function arrayLiteral(name: string): string {
  const match = APP.match(new RegExp(`const ${name} = \\[([^\\]]*)\\]`));
  assert.ok(match, `App.tsx should declare const ${name} = [...]`);
  return match[1];
}

function keywordListFor(category: string): string {
  const match = APP.match(new RegExp(`"${category}": \\[([^\\]]*)\\]`));
  assert.ok(match, `App.tsx should declare keyword labels for ${category}`);
  return match[1];
}

test("every phase-4 settings category is registered and searchable", () => {
  const categories = arrayLiteral("categories");
  for (const category of phase4Categories) {
    assert.ok(categories.includes(`"${category}"`), `${category} must be listed in categories`);
    assert.ok(APP.includes(`"${category}": [`), `${category} must have a settingLabels keyword list`);
    assert.ok(keywordListFor(category).trim().length > 0, `${category} keyword list must not be empty`);
  }
});

test("each phase-4 category is grouped and rendered behind a selectedCategory check", () => {
  const groups = APP.match(/const categoryGroups = \[([\s\S]*?)\n {2}\];/);
  assert.ok(groups, "App.tsx should declare categoryGroups");
  for (const category of phase4Categories) {
    assert.ok(groups[1].includes(`"${category}"`), `${category} must appear in a category group`);
    assert.ok(APP.includes(`selectedCategory === "${category}"`), `${category} must render its panel`);
  }
});

test("the new screens are lazy-loaded from features/settings", () => {
  for (const module of ["SearchSettings", "EditorSettings", "HandoverSettings", "MemorySettings", "FolderModes", "DesktopControlSettings"]) {
    assert.ok(
      APP.includes(`import("./features/settings/${module}")`),
      `${module} should be lazy-loaded from features/settings`,
    );
  }
});
