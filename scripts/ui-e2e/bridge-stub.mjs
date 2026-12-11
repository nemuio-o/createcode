import http from "node:http";
import https from "node:https";

const base = process.env.CC_BASE_URL || "http://127.0.0.1:8099";
const token = process.env.CC_TOKEN ?? "uitest";
const port = Number(process.env.CC_BRIDGE_PORT || 9147);
const connection = { connected: true, baseURL: base, recoveryScope: "" };
const eventStreams = new Set();
const recoveryRunID = "synthetic-interrupted-unknown";
let recoveryFixture = null;
const recoveryRequests = [];
let eventsPaused = false;
let eventResumeWaiters = [];
let historyPaused = false;
let historyResumeWaiters = [];
const backupRequests = [];

function sendJSON(res, status, value) {
  res.writeHead(status, { "Content-Type": "application/json", "Cache-Control": "no-store" });
  res.end(JSON.stringify(value));
}

async function readBody(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(chunk);
  return Buffer.concat(chunks).toString("utf8");
}

async function proxy(req, res) {
  const input = JSON.parse((await readBody(req)) || "{}");
  const inputPath = input.path || "/api/v1/health";
  const inputMethod = input.method || "GET";
  if (inputPath === "/api/v1/recovery" || /^\/api\/v1\/runs\/[^/]+\/detail$/.test(inputPath)) {
    recoveryRequests.push({ path: inputPath, method: inputMethod });
  }
  if (recoveryFixture && inputMethod === "GET" && inputPath === "/api/v1/recovery") {
    sendJSON(res, 200, { status: 200, body: JSON.stringify({ items: [recoveryFixture.item] }), headers: { "Content-Type": "application/json" } });
    return;
  }
  if (recoveryFixture && inputMethod === "GET" && inputPath === `/api/v1/runs/${recoveryRunID}/detail`) {
    sendJSON(res, 200, { status: 200, body: JSON.stringify(recoveryFixture.detail), headers: { "Content-Type": "application/json" } });
    return;
  }
  const target = base + inputPath;
  if (String(input.path || "").includes("/events/history")) {
    console.log(`event history fetch paused=${historyPaused} ${input.path}`);
    if (historyPaused) await new Promise((resolve) => historyResumeWaiters.push(resolve));
    if (res.destroyed) return;
  }
  const headers = { ...(input.headers || {}) };
  if (token) headers.authorization = "Bearer " + token;
  const upstream = await fetch(target, {
    method: inputMethod,
    headers,
    body: input.body === undefined ? undefined : input.body,
  });
  const body = await upstream.text();
  const out = {};
  upstream.headers.forEach((value, key) => {
    if (key !== "content-encoding" && key !== "content-length" && key !== "transfer-encoding") out[key] = value;
  });
  sendJSON(res, 200, { status: upstream.status, body, headers: out });
}

function proxyBackupStream(req, res, upstreamPath) {
  const target = new URL(upstreamPath, base);
  const client = target.protocol === "https:" ? https : http;
  const headers = { authorization: "Bearer " + token };
  for (const name of ["content-type", "content-length", "idempotency-key"]) {
    if (req.headers[name]) headers[name] = req.headers[name];
  }
  backupRequests.push({ method: req.method, path: upstreamPath, idempotencyKey: req.headers["idempotency-key"] || "" });
  const upstream = client.request(target, { method: req.method, headers }, (response) => {
    const out = {};
    for (const name of ["content-type", "content-disposition", "content-length", "x-content-sha256", "x-request-id", "idempotent-replay", "cache-control"]) {
      if (response.headers[name]) out[name] = response.headers[name];
    }
    res.writeHead(response.statusCode || 502, out);
    response.pipe(res);
  });
  upstream.on("error", (error) => {
    if (res.headersSent) { res.destroy(error); return; }
    sendJSON(res, 502, { error: String(error?.message || error) });
  });
  if (req.method === "GET") upstream.end();
  else req.pipe(upstream);
}

async function waitForEventsResume() {
  if (!eventsPaused) return;
  await new Promise((resolve) => eventResumeWaiters.push(resolve));
}

async function streamEvents(req, res, url) {
  const state = { session: url.searchParams.get("session") || "", lastEventID: req.headers["last-event-id"] || "", controller: new AbortController(), upstream: false, res };
  console.log(`SSE request session=${state.session || "home"} lastEventId=${state.lastEventID || "none"} paused=${eventsPaused}`);
  eventStreams.add(state);
  const cleanup = () => {
    state.controller.abort();
    eventStreams.delete(state);
  };
  res.on("close", cleanup);
  try {
    await waitForEventsResume();
    if (res.destroyed) return;
    const target = new URL("/api/v1/events", base);
    target.search = url.search;
    const headers = { Authorization: `Bearer ${token}` };
    if (req.headers["last-event-id"]) headers["Last-Event-ID"] = req.headers["last-event-id"];
    const upstream = await fetch(target, { headers, signal: state.controller.signal });
    state.upstream = true;
    res.writeHead(upstream.status, {
      "Content-Type": upstream.headers.get("content-type") || "text/event-stream",
      "Cache-Control": "no-store",
      Connection: "keep-alive",
    });
    for await (const chunk of upstream.body) {
      if (!res.write(chunk)) await new Promise((resolve) => res.once("drain", resolve));
    }
    if (!res.destroyed) res.end();
  } catch (error) {
    if (!res.destroyed && !res.writableEnded) {
      if (error.name === "AbortError" || res.headersSent) {
        res.end();
      } else {
        res.writeHead(502, { "Content-Type": "text/plain" });
        res.end("event stream unavailable");
      }
    }
  } finally {
    eventStreams.delete(state);
    console.log(`SSE closed session=${state.session || "home"}`);
  }
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url, "http://127.0.0.1");
  const path = url.pathname;
  try {
    if (path === "/__test/set-recovery-fixture" && req.method === "POST") {
      const input = JSON.parse((await readBody(req)) || "{}");
      const sessionID = typeof input.sessionID === "string" ? input.sessionID.trim() : "";
      if (!sessionID) { sendJSON(res, 400, { error: "sessionID is required" }); return; }
      recoveryFixture = {
        item: { RunID: recoveryRunID, SessionID: sessionID, Status: "interrupted_unknown", Tools: ["bash", "bash"] },
        detail: {
          run: { ID: recoveryRunID, SessionID: sessionID, Status: "interrupted_unknown", Prompt: "Synthetic local recovery request", CWD: "C:/synthetic", Error: "synthetic response loss", UpdatedAt: 1 },
          intents: [{ id: "synthetic-intent", run_id: recoveryRunID, session_id: sessionID, tool: "bash", outcome: "unknown", started_at: 1, ended_at: 0 }],
          duration_ms: 1,
          pending: 1,
          tool_counts: { bash: 1 },
        },
      };
      recoveryRequests.length = 0;
      sendJSON(res, 200, { configured: true });
      return;
    }
    if (path === "/__test/recovery-trace" && req.method === "GET") {
      sendJSON(res, 200, { requests: recoveryRequests });
      return;
    }
    if (path === "/__test/backup-trace" && req.method === "GET") {
      sendJSON(res, 200, { requests: backupRequests });
      return;
    }
    if (path === "/desktop-api/connection") {
      sendJSON(res, 200, connection);
      return;
    }
    if (path === "/desktop-api/request" && req.method === "POST") {
      await proxy(req, res);
      return;
    }
    if (path === "/desktop-api/backup/export" && req.method === "GET") {
      proxyBackupStream(req, res, "/api/v1/backup/export");
      return;
    }
    if (path === "/desktop-api/backup/verify" && req.method === "POST") {
      proxyBackupStream(req, res, "/api/v1/backup/verify-upload");
      return;
    }
    if (path === "/desktop-api/backup/restore" && req.method === "POST") {
      proxyBackupStream(req, res, "/api/v1/restore" + url.search);
      return;
    }
    if (path === "/desktop-api/events") {
      await streamEvents(req, res, url);
      return;
    }
    if (path === "/__test/interrupt-events" && req.method === "POST") {
      eventsPaused = true;
      const session = url.searchParams.get("session") || "";
      let dropped = 0;
      for (const state of eventStreams) {
        if (state.upstream && (!session || state.session === session)) {
          state.controller.abort();
          dropped++;
        }
      }
      console.log(`SSE interrupt session=${session || "all"} dropped=${dropped}`);
      sendJSON(res, 200, { dropped, paused: eventsPaused });
      return;
    }
    if (path === "/__test/resume-events" && req.method === "POST") {
      eventsPaused = false;
      const waiters = eventResumeWaiters;
      eventResumeWaiters = [];
      for (const resolve of waiters) resolve();
      console.log(`SSE resumed pending=${waiters.length}`);
      sendJSON(res, 200, { paused: eventsPaused, resumed: waiters.length });
      return;
    }
    if (path === "/__test/pause-history" && req.method === "POST") {
      historyPaused = true;
      sendJSON(res, 200, { paused: historyPaused });
      return;
    }
    if (path === "/__test/resume-history" && req.method === "POST") {
      historyPaused = false;
      const waiters = historyResumeWaiters;
      historyResumeWaiters = [];
      for (const resolve of waiters) resolve();
      sendJSON(res, 200, { paused: historyPaused, resumed: waiters.length });
      return;
    }
    if (path === "/__test/event-status" && req.method === "GET") {
      sendJSON(res, 200, { paused: eventsPaused, streams: [...eventStreams].map(({ session, upstream, lastEventID }) => ({ session, upstream, lastEventID })) });
      return;
    }
    if (path === "/desktop-api/drafts" || path === "/desktop-api/new-sections" || path === "/desktop-api/live-injections") {
      if (req.method === "GET") {
        sendJSON(res, 200, []);
        return;
      }
      if (req.method === "POST") {
        sendJSON(res, 200, { id: "stub" });
        return;
      }
      if (req.method === "DELETE") {
        res.writeHead(204);
        res.end();
        return;
      }
    }
    res.writeHead(404);
    res.end("not found");
  } catch (error) {
    if (res.destroyed || res.writableEnded) return;
    if (res.headersSent) {
      res.end();
      return;
    }
    sendJSON(res, 502, { detail: String(error && error.message ? error.message : error) });
  }
});

server.listen(port, "127.0.0.1", () => {
  console.log(`bridge stub on http://127.0.0.1:${port} -> ${base}`);
});
