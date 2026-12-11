import assert from "node:assert/strict";
import test from "node:test";
import { projectDisplayName } from "./projectName.ts";

test("a project goes by its name, else its last folder, never the raw path", () => {
  assert.equal(projectDisplayName({ name: "Gradebook", path: "C:/src/gradebook" }), "Gradebook");
  assert.equal(projectDisplayName({ name: "", path: "C:\\Users\\me\\AppData\\Local\\Temp\\work" }), "work");
  assert.equal(projectDisplayName({ name: "", path: "/home/me/work/" }), "work");
  assert.equal(projectDisplayName({ path: "/" }), "/");
});
