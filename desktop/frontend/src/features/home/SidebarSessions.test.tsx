import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Notice, Run, Session } from "../../api";
import SidebarSessions, { groupProjectSessions, sessionIndicator } from "./SidebarSessions";
import type { Approval } from "../../api";
import { sameDirectory } from "../conversation/projectLabel";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

const task = (id: string, cwd: string): Session => ({ id, cwd, title: id, model: "", mode: "", pinned: false, archived: false, updated_at: 0 });
const run = (Status: string): Run => ({ ID: "run", SessionID: "task", Status, Prompt: "", CWD: "", Error: "", UpdatedAt: 0 });
const notice = (read_at: number): Notice => ({ id: 1, session: "task", type: "completed", payload: "", created_at: 1, read_at });

test("project association groups separate working folders without changing task cwd", () => {
  const sessions = [task("a", "/work/a"), task("b", "/work/b"), task("c", "/other")];
  const groups = groupProjectSessions(sessions, [{ path: "/project", name: "Project", sessions: 2 }], { a: "/project", b: "/project" });
  assert.equal(groups.length, 2);
  assert.deepEqual([...groups[0].folders.keys()], ["/work/a", "/work/b"]);
  assert.equal(groups[0].folders.get("/work/a")?.[0].cwd, "/work/a");
  assert.equal(groups[1].path, "/other");
});

test("auto-registered folders collapse into their named project and keep nested folders", () => {
  const projects = [
    { path: "C:/x/mainhome", name: "", sessions: 0 },
    { path: "C:/x/mainhome/ws/src", name: "", sessions: 0 },
    { path: "C:/x/mainhome/ws", name: "", sessions: 0 },
    { path: "C:\\x\\mainhome\\ws", name: "ws", sessions: 0 },
  ];
  const sessions = [task("root", "C:/x/mainhome/ws"), task("nested", "C:/x/mainhome/ws/src"), task("home", "C:/x/mainhome")];
  const groups = groupProjectSessions(sessions, projects, {});
  assert.equal(groups.length, 2);
  const ws = groups.find((group) => group.project?.name === "ws")!;
  assert.equal(ws.path, "C:\\x\\mainhome\\ws");
  assert.deepEqual([...ws.folders.keys()], ["C:/x/mainhome/ws", "C:/x/mainhome/ws/src"]);
  assert.deepEqual(ws.folders.get("C:/x/mainhome/ws/src")?.map((session) => session.id), ["nested"]);
  const home = groups.find((group) => sameDirectory(group.path, "C:/x/mainhome"))!;
  assert.equal(home.project?.name, "");
  assert.deepEqual(home.folders.get("C:/x/mainhome")?.map((session) => session.id), ["home"]);
});

test("the same folder spelled with different slashes is one group and one folder", () => {
  const sessions = [task("a", "C:/x/mainhome/ws"), task("b", "C:\\x\\mainhome\\ws")];
  const groups = groupProjectSessions(sessions, [{ path: "C:\\x\\mainhome\\ws", name: "ws", sessions: 2 }], {});
  assert.equal(groups.length, 1);
  assert.equal([...groups[0].folders.keys()].length, 1);
  assert.deepEqual(groups[0].folders.get("C:/x/mainhome/ws")?.map((session) => session.id), ["a", "b"]);
});

test("empty unnamed groups are dropped while named projects without threads remain", () => {
  const projects = [{ path: "/empty-auto", name: "", sessions: 0 }, { path: "/named", name: "Named", sessions: 0 }];
  const groups = groupProjectSessions([], projects, {});
  assert.deepEqual(groups.map((group) => group.path), ["/named"]);
  const favorite = groupProjectSessions([], [{ path: "/fav", name: "", sessions: 0, favorite: true }], {});
  assert.deepEqual(favorite.map((group) => group.path), ["/fav"]);
});

test("task indicators distinguish activity and unread completion from read or unrelated notices", () => {
  assert.equal(sessionIndicator("task", [run("running")], [notice(0)]), "running");
  assert.equal(sessionIndicator("task", [run("completed")], [notice(0)]), "unread");
  assert.equal(sessionIndicator("task", [run("completed")], [notice(2)]), "idle");
  assert.equal(sessionIndicator("task", [], [{ ...notice(0), session: "other" }]), "idle");
  assert.equal(sessionIndicator("task", [], [{ ...notice(0), type: "info" }]), "idle");
  assert.equal(sessionIndicator("task", [run("queued")], []), "queued");
});

const runFor = (ID: string, SessionID: string, Status: string, UpdatedAt: number): Run => ({ ID, SessionID, Status, Prompt: "", CWD: "", Error: "", UpdatedAt });
const sidebarSession = (id: string, cwd: string): Session => ({ id, cwd, title: id, model: "", mode: "", pinned: false, archived: false, updated_at: 0 });

function renderSidebar(overrides: Partial<Parameters<typeof SidebarSessions>[0]> = {}) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const props = {
    sessions: [], projects: [], associations: {}, runs: [], notices: [], approvals: [], activeSessionID: "",
    onOpenSession: () => {}, onOpenProject: () => {}, onPin: () => {}, onTrash: () => {},
    ...overrides,
  };
  act(() => root.render(createElement(SidebarSessions, props)));
  return { container, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

test("the sidebar renders the shared status icon with an accessible name", () => {
  const view = renderSidebar({
    sessions: [sidebarSession("waiting", "/waiting")],
    projects: [{ path: "/waiting", name: "Waiting", sessions: 1 }],
    approvals: [{ id: "approval", run_id: "run", session: "waiting", tool: "bash", args: "", status: "pending" } as Approval],
  });
  try {
    const icon = view.container.querySelector(".session-status-icon.is-waiting");
    assert.ok(icon);
    assert.match(icon?.getAttribute("aria-label") || "", /Waiting for you: Approval/);
    assert.equal(view.container.querySelectorAll(".session-indicator").length, 0);
  } finally {
    view.cleanup();
  }
});

test("each thread has a trash button beside its pin; a running thread says that it asks first", () => {
  const moved: string[] = [];
  const view = renderSidebar({
    sessions: [sidebarSession("idle", "/work"), sidebarSession("busy", "/work")],
    projects: [{ path: "/work", name: "Work", sessions: 2 }],
    runs: [runFor("r", "busy", "running", 1)],
    onTrash: (session) => { moved.push(session.id); },
  });
  try {
    const button = (id: string) => view.container.querySelector<HTMLButtonElement>(`[aria-label="Move ${id} to the trash"]`)!;
    assert.ok(button("idle").previousElementSibling?.classList.contains("session-pin"));
    act(() => { button("busy").click(); button("idle").click(); });
    assert.match(button("busy").title, /Asks before stopping/);
    assert.deepEqual(moved, ["busy", "idle"]);
  } finally { view.cleanup(); }
});
