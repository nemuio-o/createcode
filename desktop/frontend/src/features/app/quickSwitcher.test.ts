import assert from "node:assert/strict";
import test from "node:test";
import { matchScore, rankItems, switchItems } from "./quickSwitcher.ts";

const sessions = [
  { id: "old", title: "Fix login redirect", cwd: "C:\\work\\web", updated_at: 100 },
  { id: "new", title: "Add billing page", cwd: "C:\\work\\shop", updated_at: 900 },
  { id: "gone", title: "Archived work", cwd: "C:\\work\\web", archived: true, updated_at: 999 },
];
const projects = [
  { path: "C:\\work\\web", name: "Web", last_used: 50 },
  { path: "C:\\work\\shop", name: "Shop", last_used: 800 },
];

test("switchItems hides archived sessions and lists the freshest first", () => {
  const items = switchItems(sessions, projects);
  assert.deepEqual(
    items.map((item) => item.id),
    ["new", "old", "C:\\work\\shop", "C:\\work\\web"],
  );
  assert.equal(items[0].kind, "session");
  assert.equal(items[2].kind, "project");
});

test("switchItems falls back to the last folder segment for an unnamed project", () => {
  const items = switchItems([], [{ path: "C:\\work\\shop", name: "" }]);
  assert.equal(items[0].title, "shop");
});

test("switchItems lists a folder saved with both slash styles once", () => {
  const items = switchItems([], [
    { path: "C:/Users/runner/mainhome/ws", name: "ws", last_used: 100 },
    { path: "C:\\Users\\runner\\mainhome\\ws", name: "ws", last_used: 90 },
  ]);
  assert.equal(items.length, 1);
  assert.equal(items[0].kind, "project");
  assert.equal(items[0].title, "ws");
  assert.equal(items[0].id, "C:/Users/runner/mainhome/ws");
});

test("matchScore rewards prefixes and rejects out-of-order characters", () => {
  assert.ok(matchScore("billing", "bil") > 0);
  assert.ok(matchScore("billing", "bill") > matchScore("billing", "bng"));
  assert.equal(matchScore("billing", "xyz"), -1);
});

test("rankItems searches title and folder and keeps recent order for an empty query", () => {
  const items = switchItems(sessions, projects);
  assert.deepEqual(
    rankItems(items, "").map((item) => item.id),
    ["new", "old", "C:\\work\\shop", "C:\\work\\web"],
  );
  const byTitle = rankItems(items, "billing");
  assert.equal(byTitle[0].id, "new");
  const byFolder = rankItems(items, "work\\web");
  assert.ok(byFolder.some((item) => item.id === "old"));
  assert.deepEqual(rankItems(items, "no-such-thing"), []);
});

test("rankItems respects the result cap", () => {
  const items = switchItems(sessions, projects);
  assert.equal(rankItems(items, "", 2).length, 2);
});

test("switchItems labels a session with its project's name, or its folder, not the whole path", async () => {
  const { folderName } = await import("./quickSwitcher.ts");
  const items = switchItems([
    { id: "a", title: "A", cwd: "C:\\work\\shop\\", updated_at: 2 },
    { id: "b", title: "B", cwd: "D:/elsewhere/tools", updated_at: 1 },
  ], [{ path: "c:/work/shop", name: "Shop" }]);
  assert.equal(items[0].label, "Shop", "matched to the project whatever the slashes and case");
  assert.equal(items[0].detail, "C:\\work\\shop\\", "the full path stays for the tooltip and search");
  assert.equal(items[1].label, "tools", "no project: the last folder");
  assert.equal(items[2].label, "c:/work/shop", "a project row keeps its path");
  assert.equal(folderName("C:\\a\\b\\"), "b");
});

test("waitingFirst lifts sessions waiting for a decision and keeps the rest in order", async () => {
  const { waitingFirst } = await import("./quickSwitcher.ts");
  const items = switchItems([
    { id: "s1", title: "One", cwd: "", updated_at: 3 },
    { id: "s2", title: "Two", cwd: "", updated_at: 2 },
    { id: "s3", title: "Three", cwd: "", updated_at: 1 },
  ], [{ path: "C:\\p", name: "P" }]);
  assert.deepEqual(waitingFirst(items, (item) => item.id === "s3").map((item) => item.id), ["s3", "s1", "s2", "C:\\p"]);
  assert.equal(waitingFirst(items, () => false), items, "nothing waiting: the same list");
  assert.deepEqual(waitingFirst(items, (item) => item.kind === "project").map((item) => item.id), ["s1", "s2", "s3", "C:\\p"], "only sessions are lifted");
});
