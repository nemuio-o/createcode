import assert from "node:assert/strict";
import test from "node:test";
import { connectAction, connectionHost, connectionStatus } from "./connectionStatus.ts";

const en = (value: string) => value;
const ja = (_en: string, value: string) => value;

test("a connected HTTP server names its host", () => {
  assert.deepEqual(connectionStatus({ connected: true, baseURL: "http://127.0.0.1:50732" }, en), { tone: "connected", text: "Connected to 127.0.0.1:50732" });
  assert.deepEqual(connectionStatus({ connected: true, baseURL: "http://127.0.0.1:50732" }, ja), { tone: "connected", text: "127.0.0.1:50732 に接続中" });
});

test("the local pipe connection says it is this desktop's server", () => {
  assert.equal(connectionStatus({ connected: true, localPipe: true, baseURL: "http://createcode.local" }, en).text, "Connected to this desktop's local server");
});

test("a disconnected server shows the last error, or only that it is not connected", () => {
  assert.deepEqual(connectionStatus({ connected: false, baseURL: "http://127.0.0.1:8090", error: "too many requests" }, en), { tone: "failed", text: "Not connected: too many requests" });
  assert.deepEqual(connectionStatus({ connected: false, baseURL: "http://127.0.0.1:8090", error: "  " }, en), { tone: "idle", text: "Not connected" });
  assert.equal(connectionStatus({ connected: false, baseURL: "" }, ja).text, "未接続");
});

test("an unreadable URL falls back to a plain connected label", () => {
  assert.equal(connectionHost("not a url"), "");
  assert.equal(connectionHost("file:///x"), "");
  assert.equal(connectionStatus({ connected: true, baseURL: "not a url" }, en).text, "Connected");
});

test("the submit button reads Reconnect only for the server already connected", () => {
  assert.equal(connectAction({ connected: true, baseURL: "http://127.0.0.1:8090" }, "http://127.0.0.1:8090"), "reconnect");
  assert.equal(connectAction({ connected: true, baseURL: "http://127.0.0.1:8090" }, "http://127.0.0.1:9000"), "connect");
  assert.equal(connectAction({ connected: false, baseURL: "http://127.0.0.1:8090" }, "http://127.0.0.1:8090"), "connect");
  assert.equal(connectAction({ connected: true, localPipe: true, baseURL: "http://createcode.local" }, "http://createcode.local"), "connect");
});
