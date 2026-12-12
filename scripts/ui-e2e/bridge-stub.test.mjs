import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { createServer } from "node:http";
import { setTimeout as delay } from "node:timers/promises";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

async function listen(server) {
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  return server.address().port;
}

async function close(server) {
  if (!server.listening) return;
  server.closeAllConnections?.();
  await new Promise((resolve) => server.close(resolve));
}

test("bridge closes an interrupted SSE response without crashing after headers", async () => {
  const api = createServer((_req, res) => {
    res.writeHead(200, { "Content-Type": "text/event-stream", Connection: "keep-alive" });
    res.flushHeaders();
    res.write("id: 1\ndata: connected\n\n");
    setTimeout(() => res.socket?.destroy(), 40).unref();
  });
  const apiPort = await listen(api);
  const bridgePortProbe = createServer();
  const bridgePort = await listen(bridgePortProbe);
  await close(bridgePortProbe);

  const child = spawn(process.execPath, [fileURLToPath(new URL("./bridge-stub.mjs", import.meta.url))], {
    env: {
      ...process.env,
      CC_BASE_URL: `http://127.0.0.1:${apiPort}`,
      CC_TOKEN: "bridge-stub-test-token",
      CC_BRIDGE_PORT: String(bridgePort),
    },
    stdio: ["ignore", "ignore", "pipe"],
  });
  let stderr = "";
  child.stderr.setEncoding("utf8").on("data", (chunk) => { stderr += chunk; });

  try {
    let ready = false;
    for (let attempt = 0; attempt < 100; attempt++) {
      if (child.exitCode !== null) throw new Error(`bridge exited before ready: ${stderr}`);
      try {
        const response = await fetch(`http://127.0.0.1:${bridgePort}/desktop-api/connection`);
        if (response.ok) { ready = true; break; }
      } catch {}
      await delay(20);
    }
    assert.equal(ready, true, "bridge did not become ready");

    const response = await fetch(`http://127.0.0.1:${bridgePort}/desktop-api/events?session=synthetic`);
    assert.equal(response.status, 200);
    const body = await response.text();
    assert.match(body, /id: 1\ndata: connected/);
    await delay(80);
    assert.equal(child.exitCode, null, `bridge crashed after interrupted SSE: ${stderr}`);
    assert.doesNotMatch(stderr, /ERR_HTTP_HEADERS_SENT/);
  } finally {
    if (child.exitCode === null && child.signalCode === null) {
      child.kill();
      await Promise.race([once(child, "exit"), delay(2000).then(() => { throw new Error("bridge did not stop"); })]);
    }
    await close(api);
  }
});
