import assert from "node:assert/strict";
import test from "node:test";
import { defaultEntries } from "./homeOrder";
import { migrateOldLayout, OLD_TO_NEW, MOVED_AWAY } from "./migrateOldHome";

const widget = (typeId: string, row: number, column: number, visible = true) => ({ instanceId: `${typeId}-${row}-${column}`, typeId, position: { row, column, widthColumns: 2, heightRows: 2 }, visible });

test("no old layout means the default nine", () => {
  assert.deepEqual(migrateOldLayout(null).entries, defaultEntries());
  assert.equal(migrateOldLayout("broken").fromOld, false);
});

test("old widgets are read top-left first, mapped, merged and capped", () => {
  const raw = JSON.stringify({ version: 4, widgets: [widget("W06", 2, 0), widget("W02", 0, 4), widget("W01", 0, 0), widget("W20", 1, 0), widget("W34", 3, 0), widget("W99", 4, 0), widget("W08", 5, 0, false)] });
  const result = migrateOldLayout(raw);
  assert.deepEqual(result.entries.map((entry) => entry.kind), ["approvals", "running", "needs-check"]);
  assert.deepEqual(result.moved, []);
});

test("kinds taken off Home are reported once, not dropped silently", () => {
  const raw = JSON.stringify({ version: 4, widgets: [widget("W29", 0, 0), widget("W30", 0, 2), widget("W48", 1, 0), widget("W04", 2, 0)] });
  const result = migrateOldLayout(raw);
  assert.deepEqual(result.entries.map((entry) => entry.kind), ["projects"]);
  assert.deepEqual(result.moved.sort(), ["conversation", "settings"]);
});

test("every old type is either mapped or moved", () => {
  for (let number = 1; number <= 52; number++) {
    const id = `W${String(number).padStart(2, "0")}`;
    assert.ok(OLD_TO_NEW[id] || MOVED_AWAY[id], `${id} has a place`);
  }
});
