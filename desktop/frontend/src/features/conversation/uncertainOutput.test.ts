import assert from "node:assert/strict";
import test from "node:test";
import { toolResultFailed, uncertainReasons } from "./uncertainOutput.ts";
import type { StoredMessage } from "../../api";

const message = (role: string, meta?: StoredMessage["Meta"]): StoredMessage => ({ Seq: 1, Message: { role, content: "x" }, Meta: meta });

test("uncertain reasons come only from the server's codes, in a fixed order, on answers only", () => {
  assert.deepEqual(uncertainReasons(message("assistant")), []);
  assert.deepEqual(uncertainReasons(message("assistant", { uncertain: [{ code: "tool_failed" }, { code: "truncated" }, { code: "future" }] })), ["truncated", "tool_failed"]);
  assert.deepEqual(uncertainReasons(message("user", { uncertain: [{ code: "truncated" }] })), []);
});

test("a tool result counts as failed on an error flag or a non-zero exit code", () => {
  assert.equal(toolResultFailed(undefined), false);
  assert.equal(toolResultFailed(message("tool")), false);
  assert.equal(toolResultFailed(message("tool", { exit_code: 0 })), false);
  assert.equal(toolResultFailed(message("tool", { exit_code: 2 })), true);
  assert.equal(toolResultFailed(message("tool", { is_error: true })), true);
});
