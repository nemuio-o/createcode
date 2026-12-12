import assert from "node:assert/strict";
import test from "node:test";
import {
  LIVE_INJECTION_IDEMPOTENCY_TTL_MS,
  decodeLiveInjectionRecovery,
  liveInjectionOutcomeExpired,
  liveInjectionRecoveryPath,
  type LiveInjectionRecovery,
} from "./liveInjectionRecovery";

const sample: LiveInjectionRecovery = {
  version: 1,
  sessionID: "session-1",
  runID: "run-1",
  text: "Please also inspect the tests.",
  key: "request-1",
  startedAt: "2026-11-04T00:00:00.000Z",
};

test("live injection recovery is scoped to its session, run and idempotency key", () => {
  const path = liveInjectionRecoveryPath(sample.key);
  assert.equal(path, "live-injections/request-1.json");
  assert.deepEqual(decodeLiveInjectionRecovery(JSON.stringify(sample), "session:session-1", path), sample);
  assert.equal(decodeLiveInjectionRecovery(JSON.stringify(sample), "session:other", path), null);
  assert.equal(decodeLiveInjectionRecovery(JSON.stringify(sample), "session:session-1", "live-injections/other.json"), null);
  assert.throws(() => liveInjectionRecoveryPath("../escape"));
});

test("live injection idempotency expires at the server record TTL", () => {
  const startedAt = Date.parse(sample.startedAt);
  assert.equal(liveInjectionOutcomeExpired(sample.startedAt, startedAt + LIVE_INJECTION_IDEMPOTENCY_TTL_MS - 1), false);
  assert.equal(liveInjectionOutcomeExpired(sample.startedAt, startedAt + LIVE_INJECTION_IDEMPOTENCY_TTL_MS), true);
  assert.equal(liveInjectionOutcomeExpired("not-a-time", startedAt), true);
});
