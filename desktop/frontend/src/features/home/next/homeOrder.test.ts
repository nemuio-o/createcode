import assert from "node:assert/strict";
import test from "node:test";
import { addEntry, cannotAdd, defaultEntries, duplicateEntry, entriesFor, MAX_COPIES, moveEntry, newUid, parseEntries, removeEntry, resizeEntry, restoreEntry, serializeEntries, setEntryProject, setEntryView, type HomeEntry } from "./homeOrder";

const kinds = (entries: readonly HomeEntry[] | undefined) => entries?.map((entry) => entry.id);

test("a new Home starts with the 9 default kinds, each named by its kind", () => {
  assert.equal(defaultEntries().length, 9);
  assert.equal(defaultEntries()[0].id, "approvals");
  assert.equal(defaultEntries()[0].uid, "approvals");
});

test("version 1 lists become version 2: unknown kinds and repeats dropped, at most 9", () => {
  const raw = JSON.stringify({ version: 1, items: [{ id: "news", preferred: "large" }, { id: "news" }, { id: "gone" }, { id: "notes", preferred: "huge" }] });
  assert.deepEqual(parseEntries(raw), [{ uid: "news", id: "news", preferred: "large" }, { uid: "notes", id: "notes", preferred: "medium" }]);
  assert.equal(parseEntries("not json"), undefined);
  assert.equal(parseEntries(null), undefined);
  assert.equal(parseEntries(JSON.stringify({ version: 3, items: [] })), undefined);
  assert.deepEqual(parseEntries(serializeEntries(defaultEntries())), defaultEntries());
  assert.equal(JSON.parse(serializeEntries(defaultEntries())).version, 2);
});

test("version 2 keeps copies, views and project settings, and drops repeated uids and extra copies", () => {
  const raw = JSON.stringify({ version: 2, items: [
    { uid: "changes", kind: "changes", size: "large", view: "lines", settings: { project: "C:/a" } },
    { uid: "changes-x1", kind: "changes", size: "small", settings: { project: "C:/b" } },
    { uid: "changes-x1", kind: "changes", size: "small" },
    { uid: "changes-x2", kind: "changes" },
    { uid: "changes-x3", kind: "changes" },
    { uid: "notes", kind: "notes", settings: { project: "C:/a" } },
  ] });
  const entries = parseEntries(raw)!;
  assert.deepEqual(entries.map((entry) => entry.uid), ["changes", "changes-x1", "changes-x2", "notes"]);
  assert.deepEqual(entries[0], { uid: "changes", id: "changes", preferred: "large", view: "lines", settings: { project: "C:/a" } });
  assert.equal(entries[2].preferred, "medium");
  assert.equal(entries[3].settings, undefined, "only project kinds keep a project");
  assert.deepEqual(parseEntries(serializeEntries(entries)), entries);
});

test("move, resize, add, remove and undo by uid", () => {
  const start = defaultEntries();
  assert.equal(moveEntry(start, 0, 2)[2].id, "approvals");
  assert.equal(moveEntry(start, 8, 99).at(-1)?.id, start[8].id);
  assert.equal(resizeEntry(start, "notes", "large").find((entry) => entry.id === "notes")?.preferred, "large");
  assert.equal(addEntry(start, "news").length, 9, "a full Home does not grow");
  const replaced = addEntry(start, "news", "notes");
  assert.equal(replaced.length, 9);
  assert.ok(replaced.some((entry) => entry.id === "news") && !replaced.some((entry) => entry.id === "notes"));
  const { entries, removed } = removeEntry(start, "projects");
  assert.equal(entries.length, 8);
  assert.deepEqual(restoreEntry(entries, removed!), start);
  assert.equal(addEntry(entries, "news").at(-1)?.id, "news");
});

test("the title row is added at the top; other widgets at the end", () => {
  const start = defaultEntries().slice(0, 3);
  assert.equal(addEntry(start, "title")[0].id, "title");
  assert.equal(addEntry(start, "title")[0].preferred, "large");
  assert.equal(addEntry(start, "news").at(-1)?.id, "news");
});

test("a duplicate goes right after its source with the same size, view and project, up to the limits", () => {
  const start = setEntryProject(setEntryView(resizeEntry(defaultEntries().slice(0, 4), "results", "large"), "results", "share"), "results", "C:/a");
  const once = duplicateEntry(start, "results");
  const index = once.findIndex((entry) => entry.uid === "results");
  const copy = once[index + 1];
  assert.equal(copy.id, "results");
  assert.notEqual(copy.uid, "results");
  assert.equal(copy.preferred, "large");
  assert.equal(copy.view, "share");
  assert.deepEqual(copy.settings, { project: "C:/a" });
  copy.settings!.project = "C:/changed";
  assert.equal(once[index].settings?.project, "C:/a", "the copy's settings are its own");
  let many = start;
  for (let step = 0; step < 5; step++) many = duplicateEntry(many, "results");
  assert.equal(many.filter((entry) => entry.id === "results").length, MAX_COPIES);
  assert.equal(cannotAdd(many, "results"), "copies");
  assert.equal(cannotAdd(defaultEntries(), "notes"), "full");
  assert.deepEqual(duplicateEntry(defaultEntries(), "notes"), defaultEntries(), "a full Home does not grow");
  assert.equal(addEntry(many, "results").length, many.length, "adding past the copy limit does nothing");
});

test("each copy is changed and removed on its own", () => {
  const two = duplicateEntry(defaultEntries().slice(0, 3), "results");
  const copy = two.find((entry) => entry.id === "results" && entry.uid !== "results")!;
  const viewed = setEntryView(two, copy.uid, "share");
  assert.equal(viewed.find((entry) => entry.uid === "results")?.view, undefined);
  assert.equal(viewed.find((entry) => entry.uid === copy.uid)?.view, "share");
  const narrowed = setEntryProject(viewed, copy.uid, "C:/b");
  assert.deepEqual(narrowed.find((entry) => entry.uid === copy.uid)?.settings, { project: "C:/b" });
  assert.equal(setEntryProject(narrowed, copy.uid, "").find((entry) => entry.uid === copy.uid)?.settings, undefined);
  assert.deepEqual(setEntryProject(two, "approvals", "C:/b"), two, "kinds without a project ignore it");
  const { entries, removed } = removeEntry(narrowed, copy.uid);
  assert.deepEqual(kinds(entries), kinds(defaultEntries().slice(0, 3)));
  assert.deepEqual(restoreEntry(entries, removed!), narrowed);
});

test("a chosen view is saved only when it is not the first, and unknown views are dropped", () => {
  const entries = defaultEntries();
  const charted = setEntryView(entries, "results", "share");
  assert.equal(charted.find((entry) => entry.id === "results")?.view, "share");
  assert.equal(setEntryView(charted, "results", "list").find((entry) => entry.id === "results")?.view, undefined);
  assert.deepEqual(setEntryView(entries, "notes", "share"), entries);
  const raw = JSON.stringify({ version: 1, items: [{ id: "results", preferred: "medium", view: "share" }, { id: "github", preferred: "medium", view: "nope" }, { id: "notes", preferred: "medium", view: "share" }] });
  assert.deepEqual(parseEntries(raw), [{ uid: "results", id: "results", preferred: "medium", view: "share" }, { uid: "github", id: "github", preferred: "medium" }, { uid: "notes", id: "notes", preferred: "medium" }]);
  assert.equal(parseEntries(serializeEntries(charted))?.find((entry) => entry.id === "results")?.view, "share");
});

test("new uids never repeat one in use", () => {
  const entries = defaultEntries();
  let calls = 0;
  const stuck = () => (calls++ < 2 ? 0 : 0.5);
  const taken = [...entries, { uid: newUid("notes", entries, () => 0), id: "notes" as const, preferred: "medium" as const }];
  const uid = newUid("notes", taken, stuck);
  assert.ok(!taken.some((entry) => entry.uid === uid));
  assert.match(uid, /^notes-/);
});

test("the run timeline can be narrowed to one project like the other run widgets", () => {
  const entries = entriesFor(["timeline"]);
  assert.deepEqual(setEntryProject(entries, "timeline", "C:/b")[0].settings, { project: "C:/b" });
  assert.deepEqual(parseEntries(serializeEntries(setEntryProject(entries, "timeline", "C:/b")))?.[0].settings, { project: "C:/b" });
});
