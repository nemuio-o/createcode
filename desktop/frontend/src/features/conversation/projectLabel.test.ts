import assert from "node:assert/strict";
import test from "node:test";
import type { Project } from "../../api";
import { dedupeProjects, projectLabel, resolveSessionProject } from "./projectLabel.ts";

const project = (path: string, name: string): Project => ({ path, name, sessions: 0 });

const autoRegistered = (): Project[] => [
  project("C:/x/mainhome", ""),
  project("C:/x/mainhome/ws/src", ""),
  project("C:/x/mainhome/ws", ""),
  project("C:\\x\\mainhome\\ws", "ws"),
];

test("a session at the project root shows the project name without a sub-folder", () => {
  const result = projectLabel("C:\\work\\CreateCode", "", [project("C:\\work\\CreateCode", "CreateCode")]);
  assert.deepEqual(result, { kind: "project", projectName: "CreateCode", subPath: "" });
});

test("a nested folder becomes the relative sub-folder", () => {
  const result = projectLabel("C:\\work\\CreateCode\\desktop\\frontend", "", [project("C:\\work\\CreateCode", "CreateCode")]);
  assert.deepEqual(result, { kind: "project", projectName: "CreateCode", subPath: "desktop/frontend" });
});

test("forward and back slashes compare the same", () => {
  const result = projectLabel("D:/work/app/src/views", "", [project("D:\\work\\app", "App")]);
  assert.deepEqual(result, { kind: "project", projectName: "App", subPath: "src/views" });
});

test("case differences do not create a separate project label", () => {
  const result = projectLabel("c:\\WORK\\createcode\\Desktop", "", [project("C:\\work\\CreateCode", "CreateCode")]);
  assert.deepEqual(result, { kind: "project", projectName: "CreateCode", subPath: "Desktop" });
});

test("an associated project wins and reports the sub-folder inside it", () => {
  const result = projectLabel("/work/elsewhere/deep", "/work/elsewhere", []);
  assert.deepEqual(result, { kind: "project", projectName: "elsewhere", subPath: "deep" });
});

test("a session outside every project falls back to the last two segments", () => {
  assert.deepEqual(projectLabel("/tmp/scratch/notes", "", [project("/work/app", "App")], "Other folder"), { kind: "other", label: "Other folder", path: "scratch/notes" });
});

test("the deepest matching project is chosen when projects nest", () => {
  const result = projectLabel("/work/app/packages/core/src", "", [project("/work/app", "Outer"), project("/work/app/packages/core", "Core")]);
  assert.deepEqual(result, { kind: "project", projectName: "Core", subPath: "src" });
});

test("a prefix that is not a path boundary is not treated as inside the project", () => {
  const result = projectLabel("/work/application", "", [project("/work/app", "App")], "Other folder");
  assert.deepEqual(result, { kind: "other", label: "Other folder", path: "work/application" });
});

test("an empty cwd still yields an other-folder label", () => {
  assert.deepEqual(projectLabel("", "", [], "Other folder"), { kind: "other", label: "Other folder", path: "" });
});

test("an auto-registered deeper project does not hide the named parent project", () => {
  assert.deepEqual(projectLabel("C:/x/mainhome/ws/src", "", autoRegistered()), { kind: "project", projectName: "ws", subPath: "src" });
});

test("the same folder registered with both slash styles resolves to the named project", () => {
  assert.equal(resolveSessionProject("C:/x/mainhome/ws", "", autoRegistered()), "C:\\x\\mainhome\\ws");
  assert.deepEqual(projectLabel("C:\\x\\mainhome\\ws", "", autoRegistered()), { kind: "project", projectName: "ws", subPath: "" });
  assert.equal(dedupeProjects(autoRegistered()).length, 3);
});

test("dedupe keeps the named project and its original path string", () => {
  const merged = dedupeProjects([project("/work/app", ""), project("/work/app/", "App"), project("/work/app", "Second")]);
  assert.equal(merged.length, 1);
  assert.equal(merged[0].path, "/work/app/");
  assert.equal(merged[0].name, "App");
});

test("a named project wins over a deeper unnamed one but a deeper named one still wins", () => {
  const projects = [project("/work/app", "App"), project("/work/app/auto", ""), project("/work/app/auto/named", "Named")];
  assert.equal(resolveSessionProject("/work/app/auto", "", projects), "/work/app");
  assert.equal(resolveSessionProject("/work/app/auto/deep", "", projects), "/work/app");
  assert.equal(resolveSessionProject("/work/app/auto/named/deep", "", projects), "/work/app/auto/named");
});

test("the deepest containing project is used when nothing is named", () => {
  const projects = [project("/work/app", ""), project("/work/app/packages", "")];
  assert.equal(resolveSessionProject("/work/app/packages/core", "", projects), "/work/app/packages");
  assert.equal(resolveSessionProject("/elsewhere", "", projects), "");
});

test("an association resolves to the known project path and still wins over containment", () => {
  assert.equal(resolveSessionProject("C:/x/mainhome/ws/src", "c:/x/mainhome", autoRegistered()), "C:/x/mainhome");
});
