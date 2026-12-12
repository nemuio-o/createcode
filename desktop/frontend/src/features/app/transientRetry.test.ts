import assert from "node:assert/strict";
import test from "node:test";
import { createStreamReopener, isTransientFailure, retryTransient } from "./transientRetry";

const fault = (status?: number) => Object.assign(new Error("fault"), status === undefined ? {} : { status });

test("only server faults and missing answers count as transient", () => {
  assert.equal(isTransientFailure(fault()), true);
  assert.equal(isTransientFailure(fault(0)), true);
  assert.equal(isTransientFailure(fault(500)), true);
  assert.equal(isTransientFailure(fault(503)), true);
  assert.equal(isTransientFailure(fault(501)), false);
  assert.equal(isTransientFailure(fault(404)), false);
  assert.equal(isTransientFailure(fault(429)), false);
});

test("retryTransient retries a 5xx with the given waits and returns the answer", async () => {
  let calls = 0;
  const waits: number[] = [];
  const value = await retryTransient(async () => {
    calls++;
    if (calls < 3) throw fault(500);
    return "ok";
  }, { delays: [10, 20, 30], sleep: async (ms) => { waits.push(ms); } });
  assert.equal(value, "ok");
  assert.equal(calls, 3);
  assert.deepEqual(waits, [10, 20]);
});

test("retryTransient gives up after the last wait and rethrows", async () => {
  let calls = 0;
  await assert.rejects(retryTransient(async () => { calls++; throw fault(502); }, { delays: [1, 1], sleep: async () => {} }), /fault/);
  assert.equal(calls, 3);
});

test("retryTransient does not retry a client error", async () => {
  let calls = 0;
  await assert.rejects(retryTransient(async () => { calls++; throw fault(400); }, { sleep: async () => {} }));
  assert.equal(calls, 1);
});

test("retryTransient stops when the caller no longer wants the answer", async () => {
  let calls = 0;
  let wanted = true;
  await assert.rejects(retryTransient(async () => { calls++; throw fault(500); }, {
    sleep: async () => { wanted = false; },
    shouldContinue: () => wanted,
  }));
  assert.equal(calls, 1);
});

test("the stream reopener backs off, resets on open, and stops", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  let reopened = 0;
  const reopener = createStreamReopener(() => { reopened++; }, { base: 100, max: 400 });
  assert.equal(reopener.schedule(), 100);
  assert.equal(reopener.schedule(), undefined, "one pending reopen at a time");
  t.mock.timers.tick(100);
  assert.equal(reopened, 1);
  assert.equal(reopener.schedule(), 200);
  t.mock.timers.tick(200);
  assert.equal(reopener.schedule(), 400);
  t.mock.timers.tick(400);
  assert.equal(reopener.schedule(), 400, "capped at max");
  reopener.cancel();
  t.mock.timers.tick(1000);
  assert.equal(reopened, 3);
  reopener.reset();
  assert.equal(reopener.schedule(), 100);
  reopener.stop();
  t.mock.timers.tick(1000);
  assert.equal(reopened, 3);
  assert.equal(reopener.schedule(), undefined);
});
