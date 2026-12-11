import assert from "node:assert/strict";
import test from "node:test";
import { workspaceTrustState } from "./WorkspaceTrustSettings";

test("workspaceTrustState reads a trusted, inherited decision", () => {
  const state = workspaceTrustState({ root: "c:\\work\\a", trusted: true, source: "c:\\work", inherited: true, ignored: [] });
  assert.equal(state.trusted, true);
  assert.equal(state.restricted, false);
  assert.equal(state.inherited, true);
  assert.equal(state.source, "c:\\work");
});

test("workspaceTrustState fails closed on unexpected payloads", () => {
  for (const value of [null, undefined, "x", { trusted: "yes" }, { restricted: false }]) {
    const state = workspaceTrustState(value);
    assert.equal(state.trusted, false);
    assert.equal(state.restricted, true);
  }
});

test("workspaceTrustState keeps only string ignored entries", () => {
  const state = workspaceTrustState({ trusted: false, ignored: [".createcode/permissions", 3, null, ".createcode/hooks.json"] });
  assert.deepEqual(state.ignored, [".createcode/permissions", ".createcode/hooks.json"]);
});
