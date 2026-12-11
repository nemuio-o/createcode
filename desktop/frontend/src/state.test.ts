import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import {
  closeAppTab,
  connectPreferences,
  convertNewSectionTab,
  groupAppTab,
  loadPreferences,
  normalizeShowFilterServer,
  openNewSectionTab,
  openProjectTab,
  openSearchTab,
  openSessionTab,
  reorderAppTab,
  returnFromSearch,
  savePreferences,
  selectTab,
  showFilterFor,
  withShowFilter,
} from "./state.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, localStorage: dom.window.localStorage });

test("project and session tabs can be mixed without duplicates and close without deleting entities", () => {
  let prefs = loadPreferences();
  prefs = openProjectTab(prefs, "C:/work/one");
  prefs = openSessionTab(prefs, "s1", "C:/work/one");
  prefs = openProjectTab(prefs, "C:/work/two");
  prefs = openSessionTab(prefs, "s1", "C:/work/one");
  assert.deepEqual(prefs.appTabs.map((tab) => tab.kind), ["home", "project", "session", "project"]);
  assert.equal(prefs.appTabs.filter((tab) => tab.id === "session:s1").length, 1);
  const closed = closeAppTab(prefs, "session:s1");
  assert.equal(closed.appTabs.some((tab) => tab.id === "session:s1"), false);
  assert.equal(closed.activeTabId, "project:C:/work/two");
});

test("legacy preferences migrate session and project tabs and restore active selection", () => {
  localStorage.setItem("createcode.workspace", JSON.stringify({
    restore: true,
    tabs: ["s1", "s1", "s2"],
    active: "s2",
    scope: "C:/work/project",
    projectTabs: ["C:/work/project", "C:/work/project"],
  }));
  const prefs = loadPreferences();
  assert.deepEqual(prefs.appTabs.map((tab) => tab.id), [
    "home", "project:C:/work/project", "session:s1", "session:s2",
  ]);
  assert.equal(prefs.activeTabId, "session:s2");
});

test("malformed or incomplete stored tab state falls back to a usable Home tab", () => {
  localStorage.setItem("createcode.workspace", JSON.stringify({
    restore: true,
    appTabs: [{ id: "bad", kind: "session", sessionId: 7 }],
    activeTabId: "missing",
  }));
  const prefs = loadPreferences();
  assert.deepEqual(prefs.appTabs, [{ id: "home", kind: "home" }]);
  assert.equal(selectTab(prefs, "not-open"), prefs);
});

test("typed tab order and active selection survive a preference reload", () => {
  let prefs = loadPreferences();
  prefs = openSessionTab(openProjectTab(prefs, "C:/work/app"), "session-9", "C:/work/app");
  prefs = selectTab(prefs, "project:C:/work/app");
  savePreferences(prefs);
  const restored = loadPreferences();
  assert.deepEqual(restored.appTabs.map((tab) => tab.id), ["home", "project:C:/work/app", "session:session-9"]);
  assert.equal(restored.activeTabId, "project:C:/work/app");
});

test("changing the connected server clears stale tabs while a same-server connection preserves them", () => {
  const opened = openSessionTab(openProjectTab(loadPreferences(), "C:/server-a/project"), "same-id", "C:/server-a/project");
  const otherServer = connectPreferences(opened, "http://127.0.0.1:8091/");
  assert.deepEqual(otherServer.appTabs, [{ id: "home", kind: "home" }]);
  assert.equal(otherServer.activeTabId, "home");
  assert.equal(otherServer.workspaceProject, "");
  assert.equal(otherServer.serverURL, "http://127.0.0.1:8091/");
  assert.equal(connectPreferences(opened, "http://127.0.0.1:8090/").appTabs, opened.appTabs);
});

test("New sections are independent tabs, convert in place, and survive tab reorder without duplicating sessions", () => {
  localStorage.removeItem("createcode.workspace");
  let prefs = loadPreferences();
  prefs = openNewSectionTab(prefs, "draft-a");
  prefs = openNewSectionTab(prefs, "draft-b");
  prefs = openNewSectionTab(prefs, "draft-a");
  assert.deepEqual(prefs.appTabs.map((tab) => tab.id), ["home", "new:draft-a", "new:draft-b"]);
  prefs = reorderAppTab(prefs, "new:draft-b", "home");
  assert.deepEqual(prefs.appTabs.map((tab) => tab.id), ["new:draft-b", "home", "new:draft-a"]);
  prefs = convertNewSectionTab(prefs, "new:draft-a", "created-session", "C:/work/app");
  assert.deepEqual(prefs.appTabs.map((tab) => tab.id), ["new:draft-b", "home", "session:created-session"]);
  assert.equal(prefs.activeTabId, "session:created-session");
  assert.equal(prefs.appTabs.filter((tab) => tab.kind === "session" && tab.sessionId === "created-session").length, 1);
});

test("Search is a restorable tab and tab groups are optional", () => {
  let prefs = openSearchTab(loadPreferences());
  prefs = openNewSectionTab(prefs, "ungrouped");
  prefs = groupAppTab(prefs, "new:ungrouped", "Research");
  savePreferences(prefs);
  const restored = loadPreferences();
  assert.equal(restored.appTabs.find((tab) => tab.id === "search")?.kind, "search");
  assert.equal(restored.appTabs.find((tab) => tab.id === "new:ungrouped")?.groupId, "Research");
  assert.equal(restored.appTabs.find((tab) => tab.id === "home")?.groupId, undefined);
  assert.equal(closeAppTab(restored, "search").appTabs.some((tab) => tab.id === "search"), false);
});


test("conversion of a background New section does not steal the active tab", () => {
  localStorage.removeItem("createcode.workspace");
  let prefs = openNewSectionTab(loadPreferences(), "background");
  prefs = selectTab(prefs, "home");
  prefs = convertNewSectionTab(prefs, "new:background", "background-session", "C:/work");
  assert.equal(prefs.activeTabId, "home");
  assert.equal(prefs.appTabs.some((tab) => tab.id === "session:background-session"), true);
});

test("Search tab captures its origin and explicit scope without creating duplicates", () => {
  localStorage.removeItem("createcode.workspace");
  let prefs = openSessionTab(loadPreferences(), "session-a", "C:/work/a");
  const target = { originTabId: "session:session-a", scope: "session" as const, sessionId: "session-a", projectPath: "C:/work/a" };
  prefs = openSearchTab(prefs, target);
  prefs = openProjectTab(prefs, "C:/work/b");
  const projectTarget = { originTabId: "project:C:/work/b", scope: "project" as const, projectPath: "C:/work/b" };
  prefs = openSearchTab(prefs, projectTarget);
  assert.equal(prefs.appTabs.filter((tab) => tab.kind === "search").length, 1);
  const searchTab = prefs.appTabs.find((tab) => tab.kind === "search");
  assert.deepEqual(searchTab?.kind === "search" ? searchTab.target : undefined, projectTarget);
  assert.equal(prefs.activeTabId, "search");
  assert.equal(returnFromSearch(prefs).activeTabId, "project:C:/work/b");
  const afterOriginClosed = closeAppTab(prefs, "project:C:/work/b");
  assert.equal(returnFromSearch(afterOriginClosed).activeTabId, "home");
});

test("To-do expansion preferences are keyed by session and survive reload", () => {
  localStorage.removeItem("createcode.workspace");
  const prefs = { ...loadPreferences(), todoExpandedBySession: { "session-a": true, "session-b": false } };
  savePreferences(prefs);
  assert.deepEqual(loadPreferences().todoExpandedBySession, { "session-a": true, "session-b": false });
});

test("Show filters default to all, validate stored values and are kept per server", () => {
  localStorage.removeItem("createcode.workspace");
  const blank = loadPreferences();
  assert.equal(showFilterFor(blank.sidebarShow, "http://a.test"), "all");
  assert.equal(showFilterFor(blank.homeShow, "http://a.test"), "all");

  localStorage.setItem("createcode.workspace", JSON.stringify({
    restore: true,
    serverURL: "http://a.test",
    sidebarShow: { "http://a.test": "running", "http://b.test": "nonsense" },
    homeShow: { "http://a.test": "unread", "http://b.test": 7 },
  }));
  const prefs = loadPreferences();
  assert.equal(showFilterFor(prefs.sidebarShow, "http://a.test"), "running");
  assert.equal(showFilterFor(prefs.homeShow, "http://a.test"), "unread");
  assert.equal(showFilterFor(prefs.sidebarShow, "http://b.test"), "all", "invalid values fall back to all");
  assert.equal(showFilterFor(prefs.homeShow, "http://b.test"), "all", "non-string values fall back to all");
  assert.equal(showFilterFor(prefs.homeShow, "http://a.test/"), "unread", "trailing slashes are normalised");
  assert.equal(normalizeShowFilterServer(" http://a.test// "), "http://a.test");

  const perServer = withShowFilter(prefs.homeShow, "http://c.test", "approval");
  assert.equal(showFilterFor(perServer, "http://c.test"), "approval");
  assert.equal(showFilterFor(perServer, "http://a.test"), "unread", "other servers are untouched");
  assert.equal(withShowFilter(perServer, "http://c.test", "approval"), perServer, "unchanged values reuse the object");

  savePreferences({ ...prefs, sidebarShow: perServer });
  assert.equal(showFilterFor(loadPreferences().sidebarShow, "http://c.test"), "approval");
});

test("A show filter left in the old per-server key migrates once and the old key is removed", () => {
  localStorage.removeItem("createcode.workspace");
  localStorage.setItem("createcode.workspace", JSON.stringify({ restore: true, serverURL: "http://migrate.test" }));
  localStorage.setItem("createcode.show-filters.v1::http://migrate.test", JSON.stringify({ sidebarShow: "error", homeShow: "approval" }));
  const migrated = loadPreferences();
  assert.equal(showFilterFor(migrated.sidebarShow, "http://migrate.test"), "error");
  assert.equal(showFilterFor(migrated.homeShow, "http://migrate.test"), "approval");
  assert.equal(localStorage.getItem("createcode.show-filters.v1::http://migrate.test"), null, "the old key is consumed");

  savePreferences(migrated);
  assert.equal(showFilterFor(loadPreferences().sidebarShow, "http://migrate.test"), "error", "the migrated value survives a reload");
});

test("A migrated show filter does not override an existing settings-local value", () => {
  localStorage.removeItem("createcode.workspace");
  localStorage.setItem("createcode.workspace", JSON.stringify({ restore: true, serverURL: "http://keep.test", sidebarShow: { "http://keep.test": "running" } }));
  localStorage.setItem("createcode.show-filters.v1::http://keep.test", JSON.stringify({ sidebarShow: "error", homeShow: "unread" }));
  const prefs = loadPreferences();
  assert.equal(showFilterFor(prefs.sidebarShow, "http://keep.test"), "running", "the settings-local value wins");
  assert.equal(showFilterFor(prefs.homeShow, "http://keep.test"), "unread", "the missing value still migrates");
  assert.equal(localStorage.getItem("createcode.show-filters.v1::http://keep.test"), null);
});

test("Malformed legacy show filters are ignored and left in place", () => {
  localStorage.removeItem("createcode.workspace");
  localStorage.setItem("createcode.workspace", JSON.stringify({ restore: true, serverURL: "http://broken.test" }));
  localStorage.setItem("createcode.show-filters.v1::http://broken.test", "{not json");
  const prefs = loadPreferences();
  assert.equal(showFilterFor(prefs.sidebarShow, "http://broken.test"), "all");
  assert.equal(showFilterFor(prefs.homeShow, "http://broken.test"), "all");
  assert.equal(localStorage.getItem("createcode.show-filters.v1::http://broken.test"), "{not json", "unreadable data is not deleted");
});

test("Legacy show filters are migrated for every server that still has one", () => {
  localStorage.removeItem("createcode.workspace");
  localStorage.setItem("createcode.workspace", JSON.stringify({ restore: true, serverURL: "http://current.test" }));
  localStorage.setItem("createcode.show-filters.v1::http://current.test", JSON.stringify({ sidebarShow: "running" }));
  localStorage.setItem("createcode.show-filters.v1::http://other.test", JSON.stringify({ homeShow: "error" }));
  const prefs = loadPreferences();
  assert.equal(showFilterFor(prefs.sidebarShow, "http://current.test"), "running");
  assert.equal(showFilterFor(prefs.homeShow, "http://other.test"), "error", "a filter for another server is carried over too");
  assert.equal(localStorage.getItem("createcode.show-filters.v1::http://current.test"), null);
  assert.equal(localStorage.getItem("createcode.show-filters.v1::http://other.test"), null);
});
