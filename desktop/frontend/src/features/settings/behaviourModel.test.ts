import assert from "node:assert/strict";
import test from "node:test";
import {
  behaviourChanges,
  cleanList,
  editorCommandIssue,
  emptyBehaviourSettings,
  firstFileFromTree,
  folderModeRows,
  folderModeRowsIssue,
  folderModesFrom,
  handoverDraftView,
  handoverFileIssue,
  handoverFilesIssue,
  handoverEntries,
  hasChanges,
  listAdd,
  listRemove,
  listUpdate,
  memoryLines,
  memorySuggestions,
  memoryText,
  parseBehaviourSettings,
  searchCheckView,
  searxngEnvironmentOverride,
  searxngUrlIssue,
  settingsPath,
} from "./behaviourModel.ts";

test("parseBehaviourSettings reads every behaviour field and defaults missing ones", () => {
  const parsed = parseBehaviourSettings({
    desktopControl: true,
    desktopAllowedApps: ["notepad", "calc"],
    keepAwake: true,
    editorCommand: "code -g",
    handoverFiles: ["HANDOFF.md"],
    folderModes: { "C:/work/a": "build" },
    searxngURL: "http://127.0.0.1:8080",
  });
  assert.deepEqual(parsed, {
    desktopControl: true,
    desktopAllowedApps: ["notepad", "calc"],
    keepAwake: true,
    editorCommand: "code -g",
    handoverFiles: ["HANDOFF.md"],
    folderModes: { "C:/work/a": "build" },
    searxngURL: "http://127.0.0.1:8080",
  });
  assert.deepEqual(parseBehaviourSettings({}), emptyBehaviourSettings);
  assert.deepEqual(parseBehaviourSettings({ editorCommand: null, folderModes: null }), emptyBehaviourSettings);
});

test("parseBehaviourSettings rejects a wrong shape instead of inventing values", () => {
  assert.throws(() => parseBehaviourSettings({ keepAwake: "yes" }), /invalid behaviour settings/);
  assert.throws(() => parseBehaviourSettings({ desktopAllowedApps: "notepad" }), /invalid behaviour settings/);
  assert.throws(() => parseBehaviourSettings({ desktopAllowedApps: [1] }), /invalid behaviour settings/);
  assert.throws(() => parseBehaviourSettings({ folderModes: ["a"] }), /invalid behaviour settings/);
  assert.throws(() => parseBehaviourSettings({ folderModes: { a: 1 } }), /invalid behaviour settings/);
  assert.throws(() => parseBehaviourSettings("nope"), /invalid behaviour settings/);
});

test("behaviourChanges sends only normalised differences", () => {
  const current = { ...emptyBehaviourSettings, keepAwake: false, handoverFiles: ["HANDOFF.md"], searxngURL: "http://a.example" };
  assert.deepEqual(behaviourChanges(current, current), {});
  assert.equal(hasChanges(behaviourChanges(current, current)), false);

  const padded = { ...current, handoverFiles: [" HANDOFF.md "], searxngURL: " http://a.example " };
  assert.deepEqual(behaviourChanges(current, padded), {});

  const next = { ...current, keepAwake: true, handoverFiles: ["HANDOFF.md", "docs/NOTES.md"], editorCommand: " code -g " };
  assert.deepEqual(behaviourChanges(current, next), {
    keepAwake: true,
    handoverFiles: ["HANDOFF.md", "docs/NOTES.md"],
    editorCommand: "code -g",
  });
});

test("behaviourChanges reports desktop and folder mode edits", () => {
  const current = emptyBehaviourSettings;
  const next = { ...current, desktopControl: true, desktopAllowedApps: [" notepad ", ""], folderModes: { "/a": "plan" } };
  assert.deepEqual(behaviourChanges(current, next), {
    desktopControl: true,
    desktopAllowedApps: ["notepad"],
    folderModes: { "/a": "plan" },
  });
});

test("cleanList trims, drops empties, and keeps the first duplicate", () => {
  assert.deepEqual(cleanList([" a ", "b", "", "a", "  "]), ["a", "b"]);
});

test("editorCommandIssue mirrors the server's metacharacter rules", () => {
  assert.equal(editorCommandIssue("code -g"), null);
  assert.equal(editorCommandIssue(""), null);
  assert.equal(editorCommandIssue("code\nrm"), "newline");
  assert.equal(editorCommandIssue("code && rm -rf /"), "metacharacter");
  assert.equal(editorCommandIssue("code | tee"), "metacharacter");
  assert.equal(editorCommandIssue("code > out"), "metacharacter");
});

test("searxngUrlIssue accepts http(s) and clears on empty", () => {
  assert.equal(searxngUrlIssue(""), null);
  assert.equal(searxngUrlIssue("  "), null);
  assert.equal(searxngUrlIssue("http://127.0.0.1:8080"), null);
  assert.equal(searxngUrlIssue("https://search.example"), null);
  assert.equal(searxngUrlIssue("ftp://example.com"), "invalid");
  assert.equal(searxngUrlIssue("not a url"), "invalid");
  assert.equal(searxngUrlIssue("http://"), "invalid");
});

test("searxngEnvironmentOverride understands the source hints the server may send", () => {
  assert.equal(searxngEnvironmentOverride({ searxngURLFromEnvironment: true }), true);
  assert.equal(searxngEnvironmentOverride({ searxngURLSource: "environment" }), true);
  assert.equal(searxngEnvironmentOverride({ configSources: { searxngURL: "environment" } }), true);
  assert.equal(searxngEnvironmentOverride({ configSources: { "searxng.url": "environment" } }), true);
  assert.equal(searxngEnvironmentOverride({ configSources: { searxngURL: "user" } }), false);
  assert.equal(searxngEnvironmentOverride({}), false);
  assert.equal(searxngEnvironmentOverride(null), false);
});

test("handover files must stay relative and inside the workspace", () => {
  assert.equal(handoverFileIssue("HANDOFF.md"), null);
  assert.equal(handoverFileIssue("docs\\NOTES.md"), null);
  assert.equal(handoverFileIssue(""), "empty");
  assert.equal(handoverFileIssue("/etc/passwd"), "not-relative");
  assert.equal(handoverFileIssue("C:\\secrets.md"), "not-relative");
  assert.equal(handoverFileIssue("../escape.md"), "escape");
  assert.equal(handoverFileIssue("docs/../../escape.md"), "escape");

  assert.deepEqual(handoverFilesIssue(["HANDOFF.md", "docs/NOTES.md"]), null);
  assert.deepEqual(handoverFilesIssue(["ok.md", "../bad.md"]), { row: 1, issue: "escape" });
});

test("list rows add, update, and remove without mutating the input", () => {
  const base = ["a", "b"];
  assert.deepEqual(listAdd(base), ["a", "b", ""]);
  assert.deepEqual(listUpdate(base, 1, "B"), ["a", "B"]);
  assert.deepEqual(listUpdate(base, 9, "x"), ["a", "b"]);
  assert.deepEqual(listRemove(base, 0), ["b"]);
  assert.deepEqual(listRemove(base, 9), ["a", "b"]);
  assert.deepEqual(base, ["a", "b"]);
});

test("folder mode rows round-trip and validate", () => {
  assert.deepEqual(folderModeRows({ "/b": "plan", "/a": "build" }), [{ folder: "/a", mode: "build" }, { folder: "/b", mode: "plan" }]);
  assert.deepEqual(folderModesFrom([{ folder: " /a ", mode: "build" }, { folder: "", mode: "plan" }]), { "/a": "build" });

  assert.deepEqual(folderModeRowsIssue([{ folder: "/a", mode: "build" }]), null);
  assert.deepEqual(folderModeRowsIssue([{ folder: "", mode: "build" }]), { row: 0, kind: "empty-folder" });
  assert.deepEqual(folderModeRowsIssue([{ folder: "/a", mode: "nuke" }]), { row: 0, kind: "unknown-mode" });
  assert.deepEqual(
    folderModeRowsIssue([{ folder: "C:\\Work", mode: "ask" }, { folder: "c:/work", mode: "plan" }]),
    { row: 1, kind: "duplicate-folder" },
  );
});

test("memory helpers split lines and normalise suggestions", () => {
  assert.deepEqual(memoryLines("a\r\n\n b \n"), ["a", "b"]);
  assert.equal(memoryText({ text: "hello" }), "hello");
  assert.equal(memoryText({}), "");
  assert.equal(memoryText(null), "");
  assert.deepEqual(memorySuggestions({ items: [{ text: " Always use tabs ", seq: 3 }, { text: "" }, null, { text: "x" }] }), [
    { text: "Always use tabs", seq: 3 },
    { text: "x", seq: 0 },
  ]);
  assert.deepEqual(memorySuggestions({ items: null }), []);
});

test("handover and search responses are normalised defensively", () => {
  assert.deepEqual(handoverEntries({ items: [{ path: "HANDOFF.md", exists: true, text: "# hi", bytes: 4, limited: true }] }), [
    { path: "HANDOFF.md", exists: true, text: "# hi", bytes: 4, limited: true },
  ]);
  assert.deepEqual(handoverEntries({ items: [{ exists: true }] }), []);
  assert.deepEqual(handoverEntries(undefined), []);

  assert.deepEqual(searchCheckView({ ok: true, status: 200, results: 3, message: "", url: "http://s" }), {
    ok: true, status: 200, count: 3, message: "", url: "http://s",
  });
  assert.deepEqual(searchCheckView({ ok: false, results: [{ title: "a" }, { title: "b" }] }).count, 2);
  assert.deepEqual(searchCheckView(null), { ok: false, status: 0, count: 0, message: "", url: "" });

  assert.deepEqual(handoverDraftView({ markdown: "# x", title: "T" }), { markdown: "# x", title: "T" });
  assert.deepEqual(handoverDraftView({}), { markdown: "", title: "" });
});

test("firstFileFromTree skips directories and empty paths", () => {
  assert.equal(firstFileFromTree({ items: [{ path: "src", directory: true }, { path: "src/main.ts", directory: false }] }), "src/main.ts");
  assert.equal(firstFileFromTree({ items: [{ path: "src", directory: true }] }), "");
  assert.equal(firstFileFromTree({}), "");
});

test("settingsPath scopes the request to a workspace when one is known", () => {
  assert.equal(settingsPath(""), "/settings");
  assert.equal(settingsPath("   "), "/settings");
  assert.equal(settingsPath("C:\\work\\a"), "/settings?cwd=C%3A%5Cwork%5Ca");
});
