import assert from "node:assert/strict";
import test from "node:test";
import { APIError } from "../../api.ts";
import { forkHeaders, forkPath, forkRequestBody, forkedSessionID, isForkConflict } from "./fork.ts";

test("forkPath encodes the session id", () => {
  assert.equal(forkPath("ses_abc"), "/sessions/ses_abc/fork");
  assert.equal(forkPath("a/b c"), "/sessions/a%2Fb%20c/fork");
});

test("forkRequestBody names the message seq", () => {
  assert.deepEqual(forkRequestBody(7), { message: 7 });
});

test("forkHeaders carries the idempotency key", () => {
  assert.deepEqual(forkHeaders("key-1"), { "Idempotency-Key": "key-1" });
});

test("isForkConflict matches only a 409 APIError", () => {
  assert.equal(isForkConflict(new APIError("active run", 409)), true);
  assert.equal(isForkConflict(new APIError("not found", 404)), false);
  assert.equal(isForkConflict(new Error("boom")), false);
  assert.equal(isForkConflict(null), false);
});

test("forkedSessionID reads a valid id and rejects malformed responses", () => {
  assert.equal(forkedSessionID({ id: "ses_new" }), "ses_new");
  assert.equal(forkedSessionID({ id: "  " }), null);
  assert.equal(forkedSessionID({ id: 42 }), null);
  assert.equal(forkedSessionID({}), null);
  assert.equal(forkedSessionID(null), null);
});
