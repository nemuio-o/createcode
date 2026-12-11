import assert from "node:assert/strict";
import test from "node:test";
import { APIError, request } from "../../api";
import { defaultUISettings } from "./HomeSettings";
import { saveSettingsOnConnection, SettingsConnectionChangedError } from "./settingsSave.ts";

test("settings save response from the previous connection is rejected", async () => {
  let current = { baseURL: "http://server-a", epoch: 1 };
  let release!: (value: Awaited<ReturnType<typeof request>>) => void;
  const send = ((path: string) => {
    assert.equal(path, "/ui/settings");
    return new Promise<Awaited<ReturnType<typeof request>>>((resolve) => { release = resolve; });
  }) as typeof request;
  const pending = saveSettingsOnConnection(defaultUISettings, "etag-a", current, () => current, send);
  current = { baseURL: "http://server-b", epoch: 2 };
  release({ status: 200, body: JSON.stringify(defaultUISettings), headers: { etag: "etag-new" } });
  await assert.rejects(pending, SettingsConnectionChangedError);
});

test("stale 412 does not fetch conflict state from the new connection", async () => {
  let current = { baseURL: "http://server-a", epoch: 1 };
  let release!: (error: unknown) => void;
  let calls = 0;
  const send = ((path: string) => {
    calls++;
    assert.equal(path, "/ui/settings");
    if (calls === 1) return new Promise<Awaited<ReturnType<typeof request>>>((_resolve, reject) => { release = reject; });
    return Promise.resolve({ status: 200, body: "{}", headers: {} });
  }) as typeof request;
  const pending = saveSettingsOnConnection(defaultUISettings, "etag-a", current, () => current, send);
  current = { baseURL: "http://server-b", epoch: 2 };
  release(new APIError("Conflict", 412));
  await assert.rejects(pending, SettingsConnectionChangedError);
  assert.equal(calls, 1);
});

test("a current-connection 412 rereads settings using the same connection generation", async () => {
  const current = { baseURL: "http://server-a", epoch: 4 };
  const calls: Array<{ path: string; method?: string; headers?: Record<string, string> }> = [];
  const send = (async (path: string, method?: string, _body?: unknown, headers?: Record<string, string>) => {
    calls.push({ path, method, headers });
    if (method === "PUT") throw new APIError("Conflict", 412);
    return { status: 200, body: JSON.stringify(defaultUISettings), headers: { etag: "etag-latest" } };
  }) as typeof request;
  const result = await saveSettingsOnConnection(defaultUISettings, "etag-old", current, () => current, send);
  assert.equal(result.kind, "conflict");
  assert.equal(calls.length, 2);
  assert.equal(calls[0].headers?.["If-Match"], "etag-old");
  assert.ok(calls[0].headers?.["Idempotency-Key"]);
  assert.deepEqual(calls.map((call) => [call.path, call.method]), [["/ui/settings", "PUT"], ["/ui/settings", undefined]]);
});
