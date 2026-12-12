import assert from "node:assert/strict";
import test from "node:test";
import { loadEventHistory, loadExactEvent, mergeSessionEvents, parseLiveEvent } from "./eventHistory.ts";
import type { EventRow } from "../../api";

const row = (id: number, session: string): EventRow => ({ id, session, type: "state", payload: "{}", ts: id });

test("event history pages past 200 rows, keeps order, and excludes other sessions", async () => {
  const calls: Array<[number, number]> = [];
  const result = await loadEventHistory("session-a", async (since, limit) => {
    calls.push([since, limit]);
    if (since === 0) return { items: Array.from({ length: limit }, (_, i) => row(i + 1, i % 2 ? "session-a" : "session-b")) };
    return { items: [row(501, "session-a"), row(502, "session-b")] };
  });
  assert.deepEqual(calls, [[0, 500], [500, 500]]);
  assert.equal(result.events.length, 251);
  assert.equal(result.events[0].id, 2);
  assert.equal(result.events.at(-1)?.id, 501);
  assert.equal(result.complete, true);
});

test("event history marks a bounded result as incomplete instead of claiming it is all history", async () => {
  const result = await loadEventHistory("session-a", async (since, limit) => ({
    items: Array.from({ length: limit }, (_, i) => row(since + i + 1, "session-a")),
  }));
  assert.equal(result.events.length, 10000);
  assert.equal(result.complete, false);
});

test("live replay overlaps deduplicate by id and never cross session boundaries", () => {
  assert.deepEqual(mergeSessionEvents([row(1, "session-a"), row(2, "session-b")], [row(1, "session-a"), row(3, "session-a")], "session-a").map((event) => event.id), [1, 3]);
  const parsed = parseLiveEvent({ type: "token", data: "{\"content\":\"hi\"}", lastEventId: "4" } as MessageEvent<string>, "session-a");
  assert.equal(parsed?.session, "session-a");
  assert.equal(JSON.parse(parsed?.payload || "{}").content, "hi");
  assert.equal(parseLiveEvent({ type: "message", data: "{}", lastEventId: "" } as MessageEvent<string>, "session-a"), undefined);
});

test("exact search log lookup refuses a neighboring or cross-session event", async () => {
  const args: Array<[number, number]> = [];
  const fetchPage = async (since: number, limit: number) => {
    args.push([since, limit]);
    return { items: [row(12, "session-b"), row(12, "session-a"), row(13, "session-a")] };
  };
  assert.equal((await loadExactEvent("session-a", 12, fetchPage))?.id, 12);
  assert.deepEqual(args[0], [11, 1]);
  assert.equal(await loadExactEvent("session-a", 14, fetchPage), undefined);
});
