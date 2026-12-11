import assert from "node:assert/strict";
import test from "node:test";
import { connectionLabel, connectionStatusLabel, connectionTone } from "./ConnectionStatus.tsx";

test("connection status separates API loss, auth, partial routes, SSE loss, and resync", () => {
  assert.equal(connectionLabel("offline", "reconnecting", false), "Server unavailable");
  assert.equal(connectionLabel("auth-error", "live", false), "Authentication required");
  assert.equal(connectionLabel("partial", "live", false), "Some API functions unavailable");
  assert.equal(connectionLabel("online", "reconnecting", false), "API connected; events reconnecting");
  assert.equal(connectionLabel("online", "live", true), "Synchronizing server state");
  assert.equal(connectionLabel("online", "live", false), "Server connected");
});

test("first load reports a check in progress, then a real state", () => {
  assert.equal(connectionStatusLabel(false, "checking", "connecting", false), "Checking server");
  assert.equal(connectionStatusLabel(true, "checking", "connecting", false), "Checking server");
  assert.equal(connectionStatusLabel(false, "online", "live", false), "Not connected");
  assert.equal(connectionStatusLabel(true, "online", "live", false), "Server connected");
  assert.equal(connectionStatusLabel(false, "auth-error", "live", false), "Authentication required");
  assert.equal(connectionStatusLabel(false, "offline", "live", false), "Not connected");
});

test("a busy server and each reason for not connecting get their own label and tone", () => {
  assert.equal(connectionStatusLabel(true, "partial", "live", false, false, true), "Server busy; retrying");
  assert.equal(connectionStatusLabel(false, "offline", "live", false, true), "Reconnecting to server");
  assert.equal(connectionTone(true, "online", "live", false), "online");
  assert.equal(connectionTone(true, "online", "reconnecting", false), "working");
  assert.equal(connectionTone(true, "online", "live", true), "working");
  assert.equal(connectionTone(false, "offline", "live", false, true), "working");
  assert.equal(connectionTone(true, "checking", "connecting", false), "working");
  assert.equal(connectionTone(true, "partial", "live", false), "attention");
  assert.equal(connectionTone(true, "partial", "live", false, false, true), "attention");
  assert.equal(connectionTone(false, "auth-error", "live", false), "offline");
  assert.equal(connectionTone(false, "offline", "live", false), "offline");
});
