import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import type { Project, Session } from "../../api";
import { menuTargetOf, projectMenuItems, tabMenuItems, threadMenuItems, withTabItems } from "./objectMenu";

const en = (english: string) => english;
const nothing = () => {};
const threadActions = { open: nothing, rename: nothing, pin: nothing, move: nothing, stop: nothing, archive: nothing, trash: nothing };
const projectActions = { open: nothing, newThread: nothing, favorite: nothing, rename: nothing, remove: nothing };
const session = (fields: Partial<Session> = {}) => ({ id: "s", title: "Fix login", cwd: "C:/work/repo", updated_at: 1, ...fields }) as Session;
const ids = (items: { id: string }[]) => items.map((item) => item.id);

test("a thread offers the same actions in the same order; only what cannot apply is left out", () => {
  const shut = threadMenuItems(session(), { showing: false, running: false, temporary: true }, threadActions, en);
  assert.deepEqual(ids(shut), ["open", "rename", "pin", "move", "archive", "trash"]);
  const shown = threadMenuItems(session(), { showing: true, running: false, temporary: false }, threadActions, en);
  assert.deepEqual(ids(shown), ["rename", "pin", "archive", "trash"]);
  assert.equal(shown.at(-1)?.danger, true, "the action that puts it in the trash is last and coloured");
});

test("while a run works, moving and archiving wait and say why, and it can be stopped", () => {
  const items = threadMenuItems(session(), { showing: true, running: true, temporary: true }, threadActions, en);
  assert.deepEqual(ids(items), ["rename", "pin", "move", "stop", "archive", "trash"]);
  for (const id of ["move", "archive"]) {
    const item = items.find((entry) => entry.id === id)!;
    assert.equal(item.disabled, true);
    assert.equal(item.title, "Stop the run first.");
  }
  assert.notEqual(items.find((entry) => entry.id === "trash")!.disabled, true, "the trash asks first");
});

test("a project is removed from the list last, and nothing is changed while the server is away", () => {
  const items = projectMenuItems({ path: "C:/work/repo", name: "repo" } as Project, { showing: false, offline: true }, projectActions, en);
  assert.deepEqual(ids(items), ["open", "new-thread", "favorite", "rename", "remove"]);
  assert.deepEqual(items.filter((item) => item.disabled).map((item) => item.id), ["favorite", "rename", "remove"]);
});

test("tab actions sit before what puts the thread away", () => {
  const items = threadMenuItems(session(), { showing: true, running: false, temporary: false }, threadActions, en);
  assert.deepEqual(ids(withTabItems(items, tabMenuItems({ group: nothing, close: nothing }, en))), ["rename", "pin", "tab-group", "tab-close", "archive", "trash"]);
  assert.deepEqual(ids(withTabItems([], tabMenuItems({ group: nothing }, en))), ["tab-group"], "Home cannot be closed");
});

test("the menu belongs to the marked row, and text fields keep the system menu", () => {
  const { window } = new JSDOM(`<ul><li data-thread-id="t1"><button><span id="row">Fix login</span></button><input id="field"></li></ul><div data-tab="tab-1" data-project-path="C:/work/repo"><b id="tab">repo</b></div><p id="none">text</p>`);
  const at = (id: string) => menuTargetOf(window.document.getElementById(id));
  assert.deepEqual(at("row")?.target, { threadID: "t1", projectPath: undefined, tabID: undefined });
  assert.deepEqual(at("tab")?.target, { threadID: undefined, projectPath: "C:/work/repo", tabID: "tab-1" });
  assert.equal(at("field"), null);
  assert.equal(at("none"), null);
  window.close();
});
