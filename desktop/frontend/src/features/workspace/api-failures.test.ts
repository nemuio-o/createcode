import assert from "node:assert/strict";
import test from "node:test";
import { APIError, connection, isNotGitRepository, json, request } from "../../api.ts";
import { classifyApiStatus, classifySaveFailure } from "./safety.ts";

test("API route failures are separated from transport loss and auth failures", async () => {
  const originalFetch = globalThis.fetch;
  try {
    for (const status of [401, 403, 503]) {
      globalThis.fetch = async () =>
        new Response(
          JSON.stringify({ status, body: "injected", headers: {} }),
          { status: 200 },
        );
      await assert.rejects(
        request("/status"),
        (error: unknown) => {
          assert.ok(error instanceof APIError);
          assert.equal(error.status, status);
          assert.equal(classifyApiStatus([{ ok: false, status: error.status }]),
            status === 401 ? "auth-error" : "partial");
          return true;
        },
      );
    }
    globalThis.fetch = async () => {
      throw new TypeError("injected network disconnect");
    };
    await assert.rejects(request("/status"), (error: unknown) => {
      assert.ok(error instanceof TypeError);
      assert.equal(classifyApiStatus([{ ok: false }]), "offline");
      return true;
    });
    globalThis.fetch = async () => new Response("server unavailable", { status: 502 });
    await assert.rejects(request("/status"), (error: unknown) => {
      assert.ok(error instanceof APIError);
      assert.equal(error.reachable, false);
      assert.equal(classifyApiStatus([{ ok: false, status: error.status, reachable: error.reachable }]), "offline");
      return true;
    });
    globalThis.fetch = async () => new Response(JSON.stringify({ status: 502, body: "route gateway failure", headers: {} }), { status: 200 });
    await assert.rejects(request("/status"), (error: unknown) => {
      assert.ok(error instanceof APIError);
      assert.equal(error.status, 502);
      assert.equal(error.reachable, true);
      assert.equal(classifyApiStatus([{ ok: false, status: error.status, reachable: error.reachable }]), "partial");
      return true;
    });
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("search requests propagate AbortSignal to the desktop bridge fetch", async () => {
  const originalFetch = globalThis.fetch;
  const controller = new AbortController();
  let received: AbortSignal | null | undefined;
  try {
    globalThis.fetch = async (_input, init) => {
      received = init?.signal;
      return new Response(JSON.stringify({ status: 200, body: '{"items":[]}', headers: {} }), { status: 200 });
    };
    await json("/search?q=needle", "GET", undefined, undefined, controller.signal);
    assert.equal(received, controller.signal);
  } finally { globalThis.fetch = originalFetch; }
});

test("projects and sessions stay available when settings or notifications return 503", async () => {
  const originalFetch = globalThis.fetch;
  try {
    for (const [paths, failing] of [
      [["/projects", "/settings"], "/api/v1/settings"],
      [["/sessions", "/notifications"], "/api/v1/notifications"],
    ] as const) {
      globalThis.fetch = async (_input, init) => {
        const payload = JSON.parse(String(init?.body)) as { path: string };
        const status = payload.path === failing ? 503 : 200;
        return new Response(JSON.stringify({
          status,
          body: payload.path === "/api/v1/sessions" ? '{"items":[]}' : payload.path === "/api/v1/projects" ? '{"items":[]}' : "{}",
          headers: {},
        }), { status: 200 });
      };
      const results = await Promise.allSettled(paths.map((path) => request(path)));
      assert.equal(classifyApiStatus(results.map((result) => result.status === "fulfilled"
        ? { ok: true }
        : { ok: false, status: result.reason instanceof APIError ? result.reason.status : undefined })), "partial");
      assert.equal(results[0].status, "fulfilled");
      assert.equal(results[1].status, "rejected");
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("filesystem save failures distinguish missing files from ETag conflicts", async () => {
  const originalFetch = globalThis.fetch;
  try {
    for (const [status, expected] of [
      [404, "missing"],
      [409, "conflict"],
      [412, "conflict"],
    ] as const) {
      globalThis.fetch = async () =>
        new Response(
          JSON.stringify({ status, body: "injected", headers: {} }),
          { status: 200 },
        );
      await assert.rejects(request("/fs", "PUT", "draft"), (error: unknown) => {
        assert.ok(error instanceof APIError);
        assert.equal(classifySaveFailure(error.status), expected);
        return true;
      });
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("API status returns to online after an injected outage recovers", async () => {
  const originalFetch = globalThis.fetch;
  let available = false;
  globalThis.fetch = async () => {
    if (!available) throw new TypeError("injected network disconnect");
    return new Response(
      JSON.stringify({ status: 200, body: "{}", headers: {} }),
      { status: 200 },
    );
  };
  try {
    await assert.rejects(request("/status"));
    assert.equal(classifyApiStatus([{ ok: false }]), "offline");
    available = true;
    await request("/status");
    assert.equal(classifyApiStatus([{ ok: true }]), "online");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("a full refresh distinguishes total transport loss from recovered status, notifications, and approvals", async () => {
  const originalFetch = globalThis.fetch;
  const routes = ["/sessions?limit=200", "/projects", "/status", "/notifications?limit=500", "/approvals", "/settings"];
  let unavailable = true;
  globalThis.fetch = async () => {
    if (unavailable) throw new TypeError("injected full API disconnect");
    return new Response(JSON.stringify({ status: 200, body: "{}", headers: {} }), { status: 200 });
  };
  try {
    const offline = await Promise.allSettled(routes.map((path) => request(path)));
    assert.equal(classifyApiStatus(offline.map((result) => result.status === "fulfilled"
      ? { ok: true }
      : { ok: false, status: result.reason instanceof APIError ? result.reason.status : undefined })), "offline");
    unavailable = false;
    const recovered = await Promise.allSettled(routes.map((path) => request(path)));
    assert.equal(classifyApiStatus(recovered.map((result) => ({ ok: result.status === "fulfilled" }))), "online");
    assert.equal(recovered.length, 6);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("non-Git workspaces surface guidance instead of raw git output", async () => {
  const originalFetch = globalThis.fetch;
  try {
    globalThis.fetch = async () =>
      new Response(JSON.stringify({
        status: 400,
        body: JSON.stringify({
          type: "about:blank",
          title: "not a git repository",
          status: 400,
          detail: "this workspace is not a git repository",
        }),
        headers: {},
      }), { status: 200 });
    await assert.rejects(request("/changes?cwd=C%3A%5Ctmp"), (error: unknown) => {
      assert.ok(isNotGitRepository(error));
      assert.ok(error instanceof APIError);
      assert.doesNotMatch(error.message, /fatal:|exit status|\.git/);
      return true;
    });
    assert.equal(isNotGitRepository(new APIError("x", 500, { title: "not a git repository" })), false);
    assert.equal(isNotGitRepository(new Error("not a git repository")), false);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("web sessions attach the CSRF token from the connection response to state-changing bridge calls only", async () => {
  const originalFetch = globalThis.fetch;
  const seen: Array<{ url: string; method: string; csrf: string | null }> = [];
  try {
    globalThis.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      seen.push({ url, method: init?.method || "GET", csrf: new Headers(init?.headers).get("X-CreateCode-CSRF") });
      if (url.endsWith("/connection")) {
        return new Response(JSON.stringify({ connected: true, baseURL: "http://127.0.0.1:8090", web: true, csrfToken: "csrf-from-body" }), { status: 200 });
      }
      return new Response(JSON.stringify({ status: 200, body: "{}", headers: {} }), { status: 200 });
    };
    await connection();
    await request("/status", "POST", {});
    assert.equal(seen.at(-1)?.csrf, "csrf-from-body");
    globalThis.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      seen.push({ url: String(input), method: init?.method || "GET", csrf: new Headers(init?.headers).get("X-CreateCode-CSRF") });
      return new Response(JSON.stringify({ connected: true, baseURL: "http://127.0.0.1:8090" }), { status: 200 });
    };
    await connection();
    assert.equal(seen.at(-1)?.csrf, null, "GET never carries the token");
    await request("/status", "POST", {}).catch(() => undefined);
    assert.equal(seen.at(-1)?.csrf, null, "a desktop connection without a token clears it");
  } finally {
    globalThis.fetch = originalFetch;
  }
});