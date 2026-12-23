import assert from "node:assert/strict";
import test from "node:test";
import { MAX_WIDGETS } from "./gridLayout";
import { addEntry, arrangeEntries, cannotAdd, defaultEntries, duplicateEntry, entriesFor, holdEntry, MAX_COPIES, migrateKind, moveEntry, newUid, parseEntries, pinEntries, projectEntries, removeEntry, resizeEntry, restoreEntry, serializeEntries, setEntryProject, type HomeEntry } from "./homeOrder";
import { DEFAULT_HOME, widgetKind } from "./widgetKinds";

const kinds = (entries: readonly HomeEntry[] | undefined) => entries?.map((entry) => entry.kind);
const sizes = (entries: readonly HomeEntry[] | undefined) => entries?.map((entry) => `${entry.kind} ${entry.w}x${entry.h}`);

test("a new Home starts with the 8 default kinds at their catalog sizes, each named by its kind", () => {
  const entries = defaultEntries();
  assert.equal(entries.length, 8);
  assert.deepEqual(kinds(entries), DEFAULT_HOME.map((seed) => seed.id));
  assert.deepEqual(sizes(entries), DEFAULT_HOME.map((seed) => `${seed.id} ${seed.size.w}x${seed.size.h}`));
  assert.equal(entries[0].uid, "approvals");
  assert.deepEqual(kinds(projectEntries()), ["approvals", "decision-wait", "running", "results", "resume", "uncommitted-files", "recent-commits", "failing-checks", "needs-check"]);
});

test("version 3 round-trips; unknown kinds, repeated uids and extra copies are dropped; sizes are clamped", () => {
  const raw = JSON.stringify({ version: 3, items: [
    { uid: "a", kind: "approvals", w: 9, h: 0 },
    { uid: "a", kind: "approvals", w: 1, h: 1 },
    { uid: "x", kind: "gone", w: 2, h: 2 },
    { uid: "w", kind: "week-progress", w: 4, h: 4 },
    { uid: "c1", kind: "uncommitted-files", w: 1, h: 3, settings: { project: "C:/a" } },
    { uid: "n", kind: "note", settings: { project: "C:/a" } },
  ] });
  const entries = parseEntries(raw)!;
  assert.deepEqual(entries, [
    { uid: "a", kind: "approvals", w: 6, h: 2 },
    { uid: "w", kind: "week-progress", w: 3, h: 2 },
    { uid: "c1", kind: "uncommitted-files", w: 2, h: 3, settings: { project: "C:/a" } },
    { uid: "n", kind: "note", w: 2, h: 2 },
  ]);
  assert.deepEqual(parseEntries(serializeEntries(entries)), entries);
  assert.equal(JSON.parse(serializeEntries(entries)).version, 3);
  assert.equal(parseEntries("not json"), undefined);
  assert.equal(parseEntries(null), undefined);
  assert.equal(parseEntries(JSON.stringify({ version: 4, items: [] })), undefined);
});

test("old kinds and views map to the split widgets", () => {
  assert.equal(migrateKind("approvals", "ages"), "decision-wait");
  assert.equal(migrateKind("approvals"), "approvals");
  assert.equal(migrateKind("results", "share"), "outcome-mix");
  assert.equal(migrateKind("changes", "lines"), "changed-lines");
  assert.equal(migrateKind("changes"), "uncommitted-files");
  assert.equal(migrateKind("github", "signals"), "ci-history");
  assert.equal(migrateKind("github"), "open-prs");
  assert.equal(migrateKind("usage", "daily"), "usage-daily");
  assert.equal(migrateKind("usage", "total"), "usage-by-model");
  assert.equal(migrateKind("notes"), "todos");
  assert.equal(migrateKind("restore"), "restore-points");
  assert.equal(migrateKind("shortcuts"), "pinned");
  assert.equal(migrateKind("commits"), "recent-commits");
  assert.equal(migrateKind("notifications"), "needs-check");
  assert.equal(migrateKind("title"), undefined);
  assert.equal(migrateKind("timeline", "24h"), "timeline");
  assert.equal(migrateKind("nope"), undefined);
});

test("version 1 lists migrate: repeats dropped, plans merge into to-dos, title dropped, old sizes become cells", () => {
  const raw = JSON.stringify({ version: 1, items: [
    { id: "title", preferred: "large" },
    { id: "news", preferred: "large" },
    { id: "news" },
    { id: "notes", preferred: "small" },
    { id: "plans", preferred: "medium" },
    { id: "approvals", preferred: "medium", view: "ages" },
    { id: "gone" },
  ] });
  const entries = parseEntries(raw)!;
  assert.deepEqual(sizes(entries), ["news 3x3", "todos 2x1", "decision-wait 2x2"]);
  assert.equal(entries[0].uid, "news");
});

test("version 2 keeps copies and project settings of project kinds, and drops notifications when needs-check is present", () => {
  const raw = JSON.stringify({ version: 2, items: [
    { uid: "changes", kind: "changes", size: "large", view: "lines", settings: { project: "C:/a" } },
    { uid: "changes-x1", kind: "changes", size: "small", settings: { project: "C:/b" } },
    { uid: "changes-x1", kind: "changes", size: "small" },
    { uid: "notes", kind: "notes", settings: { project: "C:/a" } },
    { uid: "running", kind: "running", size: "medium", settings: { project: "C:/a" } },
    { uid: "notifications", kind: "notifications" },
    { uid: "approvals", kind: "approvals", size: "large" },
  ] });
  const entries = parseEntries(raw)!;
  assert.deepEqual(sizes(entries), ["changed-lines 5x3", "uncommitted-files 2x1", "todos 2x1", "running 3x2", "needs-check 3x2", "approvals 5x3"]);
  assert.deepEqual(entries[0].settings, { project: "C:/a" });
  assert.deepEqual(entries[1].settings, { project: "C:/b" });
  assert.equal(entries[2].settings, undefined, "only project kinds keep a project");
  assert.deepEqual(entries[3].settings, { project: "C:/a" });
  assert.equal(entries[3].uid, "running", "an unchanged kind keeps its uid");
  assert.notEqual(entries[0].uid, "changes", "a changed kind gets a uid of its new kind");
  const twice = parseEntries(JSON.stringify({ version: 2, items: [{ uid: "needs-check", kind: "needs-check" }, { uid: "notifications", kind: "notifications" }] }))!;
  assert.deepEqual(kinds(twice), ["needs-check"]);
});

test("migration keeps at most 12 widgets", () => {
  const items = Array.from({ length: 20 }, (_, index) => ({ uid: `n${index}`, kind: index % 2 ? "note" : "news", w: 1, h: 1 }));
  const many = parseEntries(JSON.stringify({ version: 3, items: [...items, ...["approvals", "running", "results", "resume", "projects", "todos", "pinned", "releases", "connections", "activity", "timeline"].map((kind) => ({ uid: kind, kind }))] }))!;
  assert.equal(many.length, MAX_WIDGETS);
});

test("move, resize, add, remove and undo by uid", () => {
  const start = defaultEntries();
  assert.equal(moveEntry(start, 0, 2)[2].kind, "approvals");
  assert.equal(moveEntry(start, 7, 99).at(-1)?.kind, start[7].kind);
  assert.equal(addEntry(start, "news").length, 9);
  assert.deepEqual(addEntry(start, "news").at(-1), { uid: "news", kind: "news", ...widgetKind("news")!.size });
  const replaced = addEntry(start, "news", "todos");
  assert.equal(replaced.length, 8);
  assert.ok(replaced.some((entry) => entry.kind === "news") && !replaced.some((entry) => entry.kind === "todos"));
  const { entries, removed } = removeEntry(start, "changed-lines");
  assert.equal(entries.length, 7);
  assert.deepEqual(restoreEntry(entries, removed!), start);
});

test("resize clamps to the kind's min/max, and the board's columns", () => {
  const start = defaultEntries();
  const size = (entries: HomeEntry[], uid: string) => { const entry = entries.find((item) => item.uid === uid)!; return [entry.w, entry.h]; };
  assert.deepEqual(size(resizeEntry(start, "running", { w: 9, h: 9 }), "running"), [4, 3]);
  assert.deepEqual(size(resizeEntry(start, "running", { w: 0, h: 0 }), "running"), [2, 2]);
  assert.deepEqual(size(resizeEntry(start, "approvals", { w: 6, h: 2 }, 4), "approvals"), [4, 2]);
  assert.deepEqual(size(resizeEntry(start, "changed-lines", { w: 1, h: 3 }), "changed-lines"), [2, 3]);
  assert.equal(resizeEntry(start, "running", { w: 4, h: 2 })[1], start[1], "an unchanged size keeps the same entry");
});

test("a duplicate goes right after its source with the same size and project, up to the limits", () => {
  const start = setEntryProject(resizeEntry(defaultEntries().slice(0, 4), "running", { w: 4, h: 3 }), "running", "C:/a");
  const once = duplicateEntry(start, "running");
  const index = once.findIndex((entry) => entry.uid === "running");
  const copy = once[index + 1];
  assert.equal(copy.kind, "running");
  assert.notEqual(copy.uid, "running");
  assert.deepEqual([copy.w, copy.h], [4, 3]);
  assert.deepEqual(copy.settings, { project: "C:/a" });
  copy.settings!.project = "C:/changed";
  assert.equal(once[index].settings?.project, "C:/a", "the copy's settings are its own");
  let many = start;
  for (let step = 0; step < 5; step++) many = duplicateEntry(many, "running");
  assert.equal(many.filter((entry) => entry.kind === "running").length, MAX_COPIES);
  assert.equal(cannotAdd(many, "running"), "copies");
  assert.equal(addEntry(many, "running").length, many.length, "adding past the copy limit does nothing");
  assert.equal(cannotAdd([...defaultEntries(), ...entriesFor([{ id: "news", size: { w: 1, h: 1 } }, { id: "note", size: { w: 1, h: 1 } }, { id: "pinned", size: { w: 1, h: 1 } }, { id: "resume", size: { w: 1, h: 1 } }])], "activity"), "full");
});

test("each copy is changed and removed on its own; kinds without a project ignore one", () => {
  const two = duplicateEntry(defaultEntries().slice(0, 3), "running");
  const copy = two.find((entry) => entry.kind === "running" && entry.uid !== "running")!;
  const narrowed = setEntryProject(two, copy.uid, "C:/b");
  assert.deepEqual(narrowed.find((entry) => entry.uid === copy.uid)?.settings, { project: "C:/b" });
  assert.equal(narrowed.find((entry) => entry.uid === "running")?.settings, undefined);
  assert.equal(setEntryProject(narrowed, copy.uid, "").find((entry) => entry.uid === copy.uid)?.settings, undefined);
  assert.deepEqual(setEntryProject(two, "approvals", "C:/b"), two);
  const { entries, removed } = removeEntry(narrowed, copy.uid);
  assert.deepEqual(kinds(entries), kinds(defaultEntries().slice(0, 3)));
  assert.deepEqual(restoreEntry(entries, removed!), narrowed);
});

test("new uids never repeat one in use", () => {
  const entries = defaultEntries();
  let calls = 0;
  const stuck = () => (calls++ < 2 ? 0 : 0.5);
  const taken: HomeEntry[] = [...entries, { uid: newUid("todos", entries, () => 0), kind: "todos", w: 2, h: 1 }];
  const uid = newUid("todos", taken, stuck);
  assert.ok(!taken.some((entry) => entry.uid === uid));
  assert.match(uid, /^todos-/);
});

test("cell positions are saved, read back and dropped when invalid", () => {
  const raw = JSON.stringify({ version: 3, items: [
    { uid: "approvals", kind: "approvals", w: 3, h: 2, x: 2, y: 1 },
    { uid: "todos", kind: "todos", w: 2, h: 1, x: -1, y: 0 },
    { uid: "note", kind: "note", w: 2, h: 1, x: 1.5, y: 0 },
  ] });
  const entries = parseEntries(raw)!;
  assert.deepEqual(entries.map((entry) => [entry.uid, entry.x, entry.y]), [["approvals", 2, 1], ["todos", undefined, undefined], ["note", undefined, undefined]]);
  assert.deepEqual(parseEntries(serializeEntries(entries)), entries);
});

test("pinEntries saves every placed widget's cell and size, and unpins the ones not placed", () => {
  const entries: HomeEntry[] = [{ uid: "approvals", kind: "approvals", w: 3, h: 2 }, { uid: "todos", kind: "todos", w: 2, h: 1, x: 5, y: 4 }];
  const pinned = pinEntries(entries, [{ id: "approvals", column: 1, row: 2, columns: 4, rows: 2 }]);
  assert.deepEqual(pinned, [{ uid: "approvals", kind: "approvals", w: 4, h: 2, x: 1, y: 2 }, { uid: "todos", kind: "todos", w: 2, h: 1 }]);
});

test("a duplicate is not pinned on top of its original", () => {
  const entries: HomeEntry[] = [{ uid: "todos", kind: "todos", w: 2, h: 1, x: 3, y: 2 }];
  const copy = duplicateEntry(entries, "todos")[1];
  assert.equal(copy.x, undefined);
  assert.equal(copy.y, undefined);
});

test("shelved widgets are saved as held without a cell, and arrange moves widgets on and off the shelf", () => {
  const entries: HomeEntry[] = [
    { uid: "a", kind: "approvals", w: 3, h: 2, x: 0, y: 0 },
    { uid: "b", kind: "todos", w: 2, h: 1, x: 3, y: 0 },
    { uid: "c", kind: "running", w: 3, h: 2, held: true },
  ];
  const round = parseEntries(serializeEntries(entries))!;
  assert.deepEqual(round, entries);
  assert.deepEqual(parseEntries(JSON.stringify({ version: 3, items: [{ uid: "c", kind: "running", w: 3, h: 2, x: 1, y: 1, held: true }] })), [{ uid: "c", kind: "running", w: 3, h: 2, held: true }]);
  const arranged = arrangeEntries(entries, [{ id: "a", column: 0, row: 0, columns: 3, rows: 2 }, { id: "c", column: 3, row: 0, columns: 3, rows: 2 }], ["b"]);
  assert.deepEqual(arranged, [
    { uid: "a", kind: "approvals", w: 3, h: 2, x: 0, y: 0 },
    { uid: "b", kind: "todos", w: 2, h: 1, held: true },
    { uid: "c", kind: "running", w: 3, h: 2, x: 3, y: 0 },
  ]);
  assert.deepEqual(holdEntry(entries, "a")[0], { uid: "a", kind: "approvals", w: 3, h: 2, held: true });
  assert.deepEqual(holdEntry(entries, "c", false)[2], { uid: "c", kind: "running", w: 3, h: 2 });
  const { held: _held, ...copySource } = entries[2];
  assert.equal(duplicateEntry(entries, "c")[3].held, undefined, `copy of ${copySource.uid} starts off the shelf`);
});

test("arrange keeps the cell of a widget that is only out of room for now", () => {
  const entries: HomeEntry[] = [
    { uid: "a", kind: "approvals", w: 3, h: 2, x: 0, y: 0 },
    { uid: "far", kind: "todos", w: 2, h: 1, x: 6, y: 4 },
  ];
  const arranged = arrangeEntries(entries, [{ id: "a", column: 1, row: 0, columns: 3, rows: 2 }]);
  assert.deepEqual(arranged[0], { uid: "a", kind: "approvals", w: 3, h: 2, x: 1, y: 0 });
  assert.deepEqual(arranged[1], entries[1]);
});
