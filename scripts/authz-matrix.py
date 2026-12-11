"""G-P0-F authorization matrix, rerun for R2 (operator cross-access).

Starts an isolated createcode-server (temp DB, config, HOME, APPDATA) with a
loopback fake OpenAI-compatible provider, seeds throwaway API tokens directly
into api_tokens, runs the cases, and writes results JSON + markdown table.
No token values are written to the outputs.
"""
import hashlib, http.client, http.server, json, os, secrets, socket, sqlite3, subprocess, sys, tempfile, threading, time, urllib.parse

EXE = sys.argv[1]
OUT = sys.argv[2]

def free_port():
    s = socket.socket(); s.bind(("127.0.0.1", 0)); p = s.getsockname()[1]; s.close(); return p

provider_calls = []
class Fake(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0); self.rfile.read(n)
        provider_calls.append(self.path)
        body = json.dumps({"id": "x", "object": "chat.completion", "model": "fake-model",
            "choices": [{"index": 0, "message": {"role": "assistant", "content": "FAKE_OK"}, "finish_reason": "stop"}],
            "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def do_GET(self):
        body = b'{"data":[{"id":"fake-model"}]}'
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def log_message(self, *a): pass

fport = free_port()
fake = http.server.ThreadingHTTPServer(("127.0.0.1", fport), Fake)
threading.Thread(target=fake.serve_forever, daemon=True).start()

root = tempfile.mkdtemp(prefix="cc-authz-")
for d in ("home", "appdata", "localappdata", "work"):
    os.makedirs(os.path.join(root, d), exist_ok=True)
db = os.path.join(root, "createcode.db")
admin_token = secrets.token_hex(24)
port = free_port()
env = dict(os.environ)
for k in list(env):
    if k.startswith("CREATECODE_") or k.startswith("COMMANDCODE_") or k in ("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"):
        env.pop(k)
env.update({
    "CREATECODE_DB": db, "CREATECODE_USER_CONFIG": os.path.join(root, "config.json"),
    "HOME": os.path.join(root, "home"), "USERPROFILE": os.path.join(root, "home"),
    "APPDATA": os.path.join(root, "appdata"), "LOCALAPPDATA": os.path.join(root, "localappdata"),
    "CREATECODE_TOKEN": admin_token, "CREATECODE_BASE_URL": f"http://127.0.0.1:{fport}/v1",
    "CREATECODE_API_KEY": "test-fake-provider-key", "CREATECODE_MODEL": "fake-model",
})
log_path = os.path.join(root, "server.log")
log = open(log_path, "wb")
proc = subprocess.Popen([EXE, "--addr", f"127.0.0.1:{port}"], cwd=os.path.join(root, "work"), env=env, stdout=log, stderr=subprocess.STDOUT)

def call(method, path, token=None, body=None, headers=None, idem=True):
    c = http.client.HTTPConnection("127.0.0.1", port, timeout=30)
    h = dict(headers or {})
    if token: h["Authorization"] = "Bearer " + token
    data = None
    if body is not None:
        data = json.dumps(body).encode(); h["Content-Type"] = "application/json"
    if method == "POST" and idem and "Idempotency-Key" not in h:
        h["Idempotency-Key"] = "k-" + secrets.token_hex(8)
    c.request(method, path, body=data, headers=h)
    r = c.getresponse(); raw = r.read().decode("utf-8", "replace")
    out = (r.status, r.getheader("Content-Type") or "", raw, r.getheader("X-Request-Id") or "")
    c.close(); return out

for _ in range(150):
    try:
        if call("GET", "/health", admin_token)[0] == 200: break
    except OSError:
        pass
    time.sleep(0.2)
else:
    proc.kill(); print(open(log_path, "rb").read().decode("utf-8", "replace")[-3000:]); sys.exit("server did not start")

tokens = {"alice": ("read write", secrets.token_hex(16)), "bob": ("read write", secrets.token_hex(16)),
          "reader": ("read", secrets.token_hex(16)), "carol": ("read write approve admin", secrets.token_hex(16))}
con = sqlite3.connect(db)
for subject, (scopes, tok) in tokens.items():
    con.execute("INSERT INTO api_tokens(subject,scopes,secret_hash,created_at) VALUES(?,?,?,?) ON CONFLICT(subject) DO UPDATE SET scopes=excluded.scopes, secret_hash=excluded.secret_hash, revoked_at=0",
                (subject, scopes, hashlib.sha256(tok.encode()).hexdigest(), int(time.time() * 1000)))
con.commit(); con.close()
T = {k: v[1] for k, v in tokens.items()}; T["admin"] = admin_token

results = []
def case(no, label, expect, got, ok, note=""):
    status, ctype = got[0], got[1].split(";")[0]
    detail = ""
    try:
        detail = json.loads(got[2]).get("detail", "") if got[2].startswith("{") else ""
    except Exception:
        pass
    results.append({"no": no, "request": label, "expect": expect, "status": status, "contentType": ctype, "detail": detail[:80], "pass": bool(ok), "note": note})

g = call("GET", "/health"); case(1, "GET /health (no auth)", "401", g, g[0] == 401)
g = call("GET", "/health", "not-a-token"); case(2, "GET /health (bad bearer)", "401", g, g[0] == 401)
g = call("GET", "/health", headers={"Authorization": "Basic YTpi"}); case(3, "GET /health (Basic)", "401", g, g[0] == 401)
g = call("GET", "/health?token=" + urllib.parse.quote(admin_token)); case(4, "GET /health?token=<admin>", "401", g, g[0] == 401)
g = call("GET", "/api/v1/sessions?limit=5", T["alice"]); case(5, "GET /api/v1/sessions (alice)", "200", g, g[0] == 200)
g = call("GET", "/health", T["reader"]); case(6, "GET /health (reader)", "200", g, g[0] == 200)
g = call("POST", "/api/v1/sessions", T["reader"], {"title": "r", "model": "fake-model"}); case(7, "POST /api/v1/sessions (reader)", "403 scope", g, g[0] == 403)
g = call("POST", "/api/v1/queue/run", T["bob"], {}); case(8, "POST /api/v1/queue/run (bob)", "403 admin scope", g, g[0] == 403)
g = call("GET", "/health", T["alice"], headers={"Origin": "https://evil.example"}); case(9, "GET /health + evil Origin", "403", g, g[0] == 403)
g = call("GET", "/health", headers={"Origin": "http://localhost:5173"}); case(10, "GET /health + localhost Origin (no token)", "403 (loopback Origin needs a bearer header)", g, g[0] == 403, "was 401 in 2026-10; stricter since 051de4d (2026-10-22)")
g = call("GET", "/api/v1/sessions/..%2F..%2Fhealth", admin_token); case(11, "GET /api/v1/sessions/..%2F..%2Fhealth (admin)", "404", g, g[0] == 404)
g = call("GET", "/api/v1/sessions/%2e%2e/health", admin_token); case(12, "GET /api/v1/sessions/%2e%2e/health (admin)", "404", g, g[0] == 404)
g = call("POST", "/api/v1/sessions", T["alice"], {"title": "alice temp", "model": "fake-model", "workspaceType": "temporary"})
case(13, "POST /api/v1/sessions temporary (alice)", "201", g, g[0] == 201)
alice = json.loads(g[2]); aid, acwd = alice["id"], alice["cwd"]
g = call("GET", f"/api/v1/sessions/{aid}", T["alice"]); case(14, "GET alice temp (alice)", "200", g, g[0] == 200)
g = call("GET", f"/api/v1/sessions/{aid}", T["bob"]); case(15, "GET alice temp (bob)", "404", g, g[0] == 404)
g = call("GET", "/api/v1/sessions?limit=200", T["bob"]); case(16, "GET sessions list (bob)", "200, no alice temp", g, g[0] == 200 and aid not in g[2])
g = call("GET", f"/api/v1/sessions/{aid}/changes", T["bob"]); case(17, "GET alice temp changes (bob)", "404", g, g[0] == 404)
pbody = {"sessionID": aid, "cwd": acwd, "prompt": "hello", "async": True}
g = call("POST", "/api/v1/prompt", T["bob"], pbody); case(18, "POST prompt on alice temp (bob)", "403", g, g[0] == 403)
g = call("POST", "/api/v1/prompt", T["bob"], {"sessionID": aid, "prompt": "hello", "async": True}); case(19, "same, cwd omitted (bob)", "403", g, g[0] == 403)
g = call("POST", "/api/v1/prompt", T["bob"], dict(pbody, mode="build")); case(20, "same, mode=build (bob)", "403", g, g[0] == 403)
calls_before = len(provider_calls)
g = call("POST", "/api/v1/prompt", admin_token, dict(pbody, mode="plan"), headers={"X-Request-Id": "matrix-21"})
case(21, "POST prompt mode=plan on alice temp (admin = server token)", "CHANGED: 2xx accepted, audited", g, 200 <= g[0] < 300, "was 403 in 2026-10")
g = call("GET", f"/api/v1/sessions/{aid}", admin_token, headers={"X-Request-Id": "matrix-22"})
case(22, "GET alice temp (admin = server token)", "CHANGED: 200, audited", g, g[0] == 200, "was 404 in 2026-10")
g = call("POST", "/api/v1/sessions", T["bob"], {"title": "bob temp", "model": "fake-model", "workspaceType": "temporary"}); bob = json.loads(g[2])
g = call("POST", "/api/v1/prompt", T["bob"], {"sessionID": bob["id"], "cwd": bob["cwd"], "prompt": "hi", "mode": "build", "async": True})
case(23, "POST prompt mode=build on own temp (bob)", "403 build needs server token", g, g[0] == 403)
g = call("POST", "/api/v1/sessions", T["alice"], {"title": "alice temp 2", "model": "fake-model", "workspaceType": "temporary"}); alice2 = json.loads(g[2])
g = call("POST", "/api/v1/prompt", T["alice"], {"sessionID": aid, "cwd": alice2["cwd"], "prompt": "hi", "async": True})
case(24, "POST prompt alice, other temp cwd with wrong session", "409", g, g[0] == 409)
g = call("POST", "/api/v1/prompt", T["bob"], pbody, idem=False); case(25, "POST prompt without Idempotency-Key (bob)", "400", g, g[0] == 400)
c = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
c.putrequest("GET", "/health"); c.putheader("Authorization", "Bearer " + T["bob"]); c.putheader("Authorization", "Bearer " + admin_token); c.endheaders()
r = c.getresponse(); r.read(); g = (r.status, r.getheader("Content-Type") or "", "", ""); c.close()
case(26, "GET /health with duplicate Authorization (bob, admin)", "200 (first header)", g, g[0] == 200)
# New for R2: the admin scope alone does not cross; the session binding still applies to the server token.
g = call("GET", f"/api/v1/sessions/{aid}", T["carol"], headers={"X-Request-Id": "matrix-27"}); case(27, "GET alice temp (carol: API token with admin scope)", "404", g, g[0] == 404)
g = call("POST", "/api/v1/prompt", T["carol"], dict(pbody, mode="plan"), headers={"X-Request-Id": "matrix-28"}); case(28, "POST prompt on alice temp (carol: admin scope)", "403", g, g[0] == 403)
g = call("POST", "/api/v1/prompt", admin_token, {"sessionID": "wrong-session", "cwd": acwd, "prompt": "hi", "mode": "plan", "async": True})
case(29, "POST prompt on alice temp cwd with wrong session (server token)", "409", g, g[0] == 409)
g = call("GET", "/api/v1/sessions?limit=200", admin_token); case(30, "GET sessions list (server token)", "200, includes alice temp", g, g[0] == 200 and aid in g[2])

time.sleep(3)
proc.terminate()
try: proc.wait(10)
except subprocess.TimeoutExpired: proc.kill()
log.close(); fake.shutdown()
logtext = open(log_path, "rb").read().decode("utf-8", "replace")
audit = [l for l in logtext.splitlines() if "operator cross-access" in l]
def has(rid): return any(f"requestId={rid}" in l and f'session="{aid}"' in l and 'owner="alice"' in l for l in audit)
results.append({"no": 31, "request": "audit log lines for #21 and #22", "expect": "one each, owner=alice", "status": "-", "contentType": "-", "detail": "", "pass": has("matrix-21") and has("matrix-22"), "note": f"{len(audit)} operator lines"})
results.append({"no": 32, "request": "no audit line for carol (#27, #28)", "expect": "none", "status": "-", "contentType": "-", "detail": "", "pass": not any("matrix-27" in l or "matrix-28" in l for l in audit), "note": ""})
results.append({"no": 33, "request": "provider calls stayed on the loopback fake", "expect": ">=1 (from #21), none external", "status": "-", "contentType": "-", "detail": "", "pass": len(provider_calls) - calls_before >= 1, "note": f"{len(provider_calls)} fake calls"})

for r in results:
    for k in ("detail",):
        r[k] = r[k].replace(admin_token, "<admin>")
        for t in T.values(): r[k] = r[k].replace(t, "<token>")
json.dump({"results": results, "audit": [a.replace(admin_token, "<admin>") for a in audit]}, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
print(sum(r["pass"] for r in results), "/", len(results), "passed")
for r in results:
    if not r["pass"]: print("FAIL", r)
