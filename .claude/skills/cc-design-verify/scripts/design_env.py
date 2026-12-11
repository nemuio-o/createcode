"""Isolated environment for checking the CreateCode desktop UI in a browser.

Usage: python -I design_env.py <createcode-server.exe> <createcode-desktop.exe> <desktop dir> <out dir>

Starts createcode-server and the desktop app in -browser-dev mode with a temp
DB, config, HOME, USERPROFILE and APPDATA (never the real ~/.createcode), plus
a loopback fake model provider, so nothing leaves the machine:
- a prompt containing PLAN_PROBE gets an update_plan tool call (plan steps card);
- SUBMIT_PROBE gets a submit_plan call (plan approval in the decision box);
- FETCH_PROBE <url> / READ_PROBE <path> get a webfetch / read tool call;
- BASH_PROBE <command> gets a bash tool call (a command approval in ask mode);
- WRITE_PROBE gets a write tool call that creates or overwrites notes/proposal.txt
  with "alpha\nbeta\ngamma\n" (three lines) while the write tool is available,
  then, once the tool result comes back, plain text "WRITE_DONE";
- SLOW_PROBE waits 45 s before answering, so the run stays running and can be stopped;
- FAIL_PROBE gets an HTTP 400 from the provider, so the run fails; RETRY_PROBE then answers normally;
- LONG_PROBE gets a long answer (long paragraph, long path, long unbroken token, a table);
- TRUNC_PROBE gets an answer stopped by the length limit (finish_reason "length");
- FILTER_PROBE gets an answer stopped by the safety filter (finish_reason "content_filter");
- ASK_PROBE gets an ask_user tool call with two questions (Scope: one answer;
  Checks: multi_select) while ask_user is available, then, once the tool result
  comes back, plain text "ASK_DONE" followed by the answers;
- LOOP_PROBE answers every request with the same glob call, so the third identical
  call asks for approval (reason repeated_tool_call);
- RESUME_PROBE answers plain text "RESUME_NOT_DONE" (only text replies count as
  turns; the done command "exit 1" fails), so a bounded goal run with maxTurns 1
  hits the turn limit and fails with stop_reason "max-turns"; when the
  last user text contains the server's resume instruction ("The previous attempt
  reached its turn limit") it answers plain text "RESUME_DONE". Create a
  resumable goal run through the API (both POSTs need an Idempotency-Key header):
    POST /api/v1/prompt
      {"sessionID":"<session>","prompt":"RESUME_PROBE","mode":"plan",
       "goal":"probe goal","done":"exit 1","maxTurns":1,"async":true}
    # poll GET /api/v1/runs/<runID>/detail until run.Status is "failed"
    # and run.StopReason is "max-turns"
    POST /api/v1/runs/<runID>/resume  {"maxTurns":1}
- a request with image parts gets "IMAGE_RECEIVED n=<count>";
- anything else gets "FAKE_OK".
The desktop app serves <desktop dir>/frontend/dist, so build the frontend first.
GATE_RATE_LIMIT=<requests per minute> raises the server's rate limit for scripted checks.
Writes <out dir>/env.json with the UI URL once ready, then stays up until killed or
until a file named "stop" appears in <out dir> (how the Playwright checks shut it down).
"""
import json, os, secrets, socket, subprocess, sys, tempfile, threading, time, http.server, http.client


def _inside_tempfile(path):
    base = os.path.realpath(tempfile.gettempdir())
    target = os.path.realpath(path)
    try:
        return os.path.commonpath([base, target]) == base
    except ValueError:
        return False


def require_inside_tempfile(label, path):
    """Fail closed unless path is inside tempfile.gettempdir()."""
    if not _inside_tempfile(path):
        sys.exit(
            f"Refusing to start the isolated environment: {label} ({path}) is outside the temporary directory "
            f"({tempfile.gettempdir()}). Checks must never use the real user profile."
        )
    return os.path.realpath(path)


SERVER_EXE, DESKTOP_EXE, DESKTOP_DIR, OUT = sys.argv[1:5]
OUT = require_inside_tempfile("out dir", OUT)
os.makedirs(OUT, exist_ok=True)

def free_port():
    s = socket.socket(); s.bind(("127.0.0.1", 0)); p = s.getsockname()[1]; s.close(); return p

plog = open(os.path.join(OUT, "provider.jsonl"), "a", encoding="utf-8")

# Substring of internal/server resumeInstruction; a resumed run's prompt is this.
RESUME_INSTRUCTION = "The previous attempt reached its turn limit"

def reply(handler, payload):
    body = json.dumps(payload).encode()
    handler.send_response(200); handler.send_header("Content-Type", "application/json")
    handler.send_header("Content-Length", str(len(body))); handler.end_headers(); handler.wfile.write(body)

def text(content):
    return {"id": "x", "object": "chat.completion", "model": "fake-model",
            "choices": [{"index": 0, "message": {"role": "assistant", "content": content}, "finish_reason": "stop"}],
            "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}

class Fake(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        req = json.loads(self.rfile.read(n) or b"{}")
        msgs = req.get("messages", [])
        images, user_text, has_tool = 0, "", False
        last_user = max([i for i, m in enumerate(msgs) if m.get("role") == "user"], default=-1)
        for i, m in enumerate(msgs):
            c = m.get("content")
            if m.get("role") == "tool" and i > last_user: has_tool = True
            if isinstance(c, list):
                for part in c:
                    if part.get("type") in ("image_url", "image", "input_image"): images += 1
                    if part.get("type") == "text" and m.get("role") == "user": user_text = part.get("text", "")
            elif m.get("role") == "user" and isinstance(c, str):
                user_text = c
        plog.write(json.dumps({"t": time.time(), "path": self.path, "images": images, "tool_result": has_tool, "user": user_text[:200],
                               "tools": [t.get("function", {}).get("name") for t in req.get("tools", [])][:80]}) + "\n"); plog.flush()
        if "FETCH_PROBE" in user_text:
            if not has_tool:
                url = user_text.split("FETCH_PROBE", 1)[1].strip().split()[0]
                return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                    "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                      "tool_calls": [{"id": "call_fetch", "type": "function", "function": {"name": "webfetch", "arguments": json.dumps({"url": url})}}]}}],
                                    "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
            result = ""
            for m in msgs:
                if m.get("role") == "tool":
                    c = m.get("content")
                    result = c if isinstance(c, str) else json.dumps(c)
            plog.write(json.dumps({"fetch_result_head": result[:300], "fetch_result_len": len(result)}) + "\n"); plog.flush()
            return reply(self, text(f"FETCH_RESULT len={len(result)} head={result[:80]!r}"))
        if "READ_PROBE" in user_text:
            if not has_tool:
                path = user_text.split("READ_PROBE", 1)[1].strip()
                return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                    "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                      "tool_calls": [{"id": "call_read", "type": "function", "function": {"name": "read", "arguments": json.dumps({"path": path})}}]}}],
                                    "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
            result = ""
            for m in msgs:
                if m.get("role") == "tool":
                    c = m.get("content")
                    result = c if isinstance(c, str) else json.dumps(c)
            plog.write(json.dumps({"read_result_head": result[:200]}) + "\n"); plog.flush()
            return reply(self, text(f"READ_RESULT {result[:120]!r}"))
        if "LOOP_PROBE" in user_text:
            return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                  "tool_calls": [{"id": "call_loop", "type": "function", "function": {"name": "glob", "arguments": json.dumps({"pattern": "*"})}}]}}],
                                "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
        if RESUME_INSTRUCTION in user_text:
            return reply(self, text("RESUME_DONE"))
        if "RESUME_PROBE" in user_text:
            # Only a text reply counts toward a goal run's turn limit; the done command
            # ("exit 1") then fails, so maxTurns 1 stops the run at "max-turns".
            return reply(self, text("RESUME_NOT_DONE"))
        if "ASK_PROBE" in user_text:
            tool_names = [t.get("function", {}).get("name") for t in req.get("tools", [])]
            if "ask_user" not in tool_names:
                return reply(self, text("ASK_UNAVAILABLE"))
            if not has_tool:
                args = json.dumps({"questions": [
                    {"header": "Scope", "question": "Which part should I change first?",
                     "options": [{"label": "Server", "description": "Go API"},
                                 {"label": "Screen", "description": "React UI"}]},
                    {"header": "Checks", "question": "Which checks should run?", "multi_select": True,
                     "options": [{"label": "Unit tests"}, {"label": "Type check"}, {"label": "Browser"}],
                     "allow_custom": True}]})
                return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                    "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                      "tool_calls": [{"id": "call_ask", "type": "function", "function": {"name": "ask_user", "arguments": args}}]}}],
                                    "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
            result = ""
            for m in msgs:
                if m.get("role") == "tool":
                    c = m.get("content")
                    result = c if isinstance(c, str) else json.dumps(c)
            plog.write(json.dumps({"ask_result_head": result[:300]}) + "\n"); plog.flush()
            return reply(self, text(f"ASK_DONE {result[:400]}"))
        if "SUBMIT_PROBE" in user_text and not has_tool:
            args = json.dumps({"summary": "Add a greeting helper and cover it with a test.",
                               "steps": ["Add greet() to src/alpha.ts", "Export it from the module", "Add a unit test for greet()"],
                               "files": ["src/alpha.ts", "src/alpha.test.ts"],
                               "verification": ["Run the unit tests", "Check the exported name"]})
            return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                  "tool_calls": [{"id": "call_submit", "type": "function", "function": {"name": "submit_plan", "arguments": args}}]}}],
                                "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
        if "PLAN_PROBE" in user_text and not has_tool:
            args = json.dumps({"steps": [{"step": "Read the README", "status": "completed"},
                                         {"step": "Draft the change", "status": "in_progress"},
                                         {"step": "Run the tests", "status": "pending"}]})
            return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                  "tool_calls": [{"id": "call_plan", "type": "function", "function": {"name": "update_plan", "arguments": args}}]}}],
                                "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
        if "BASH_PROBE" in user_text:
            if not has_tool:
                cmd = user_text.split("BASH_PROBE", 1)[1].strip() or "echo probe"
                return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                    "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                      "tool_calls": [{"id": "call_bash", "type": "function", "function": {"name": "bash", "arguments": json.dumps({"command": cmd})}}]}}],
                                    "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
            return reply(self, text("BASH_DONE"))
        if "WRITE_PROBE" in user_text:
            tool_names = [t.get("function", {}).get("name") for t in req.get("tools", [])]
            if "write" not in tool_names:
                return reply(self, text("WRITE_UNAVAILABLE"))
            if not has_tool:
                args = json.dumps({"path": "notes/proposal.txt", "content": "alpha\nbeta\ngamma\n"})
                return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                    "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": None,
                                      "tool_calls": [{"id": "call_write", "type": "function", "function": {"name": "write", "arguments": args}}]}}],
                                    "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
            result = ""
            for m in msgs:
                if m.get("role") == "tool":
                    c = m.get("content")
                    result = c if isinstance(c, str) else json.dumps(c)
            plog.write(json.dumps({"write_result_head": result[:200]}) + "\n"); plog.flush()
            return reply(self, text("WRITE_DONE"))
        if "SLOW_PROBE" in user_text:
            time.sleep(45)
            return reply(self, text("SLOW_DONE"))
        if "FAIL_PROBE" in user_text and "RETRY_PROBE" not in user_text:
            body = json.dumps({"error": {"message": "FAIL_PROBE: the fake provider rejected this request", "type": "invalid_request_error"}}).encode()
            self.send_response(400); self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
            return
        if "LONG_PROBE" in user_text:
            para = ("This paragraph is deliberately long so that wrapping, line length and clamping can be checked on every window size. " * 12).strip()
            path = "C:/src/gradebook/apps/web/src/routes/(teacher)/classes/[classId]/attendance/history/+page.svelte"
            token = "x" * 180
            table = "| File | Change |\n|---|---|\n" + "\n".join(f"| {path} | updated line {i} |" for i in range(1, 6))
            return reply(self, text(f"{para}\n\nPath: `{path}`\n\nToken: {token}\n\n{table}"))
        if "TRUNC_PROBE" in user_text:
            return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                "choices": [{"index": 0, "message": {"role": "assistant", "content": "TRUNCATED_ANSWER partial"}, "finish_reason": "length"}],
                                "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
        if "FILTER_PROBE" in user_text:
            return reply(self, {"id": "x", "object": "chat.completion", "model": "fake-model",
                                "choices": [{"index": 0, "message": {"role": "assistant", "content": "FILTERED_ANSWER"}, "finish_reason": "content_filter"}],
                                "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
        if images:
            return reply(self, text(f"IMAGE_RECEIVED n={images}"))
        return reply(self, text("FAKE_OK"))
    def do_GET(self):
        reply(self, {"data": [{"id": "fake-model"}]})
    def log_message(self, *a): pass

fport = free_port()
fake = http.server.ThreadingHTTPServer(("127.0.0.1", fport), Fake)
threading.Thread(target=fake.serve_forever, daemon=True).start()

root = require_inside_tempfile("GATE_ROOT", os.environ.get("GATE_ROOT") or tempfile.mkdtemp(prefix="cc-gates-"))
outside = os.path.join(root, "outside-shared")
os.makedirs(outside, exist_ok=True)
open(os.path.join(outside, "shared-note.txt"), "w", encoding="utf-8").write("OUTSIDE_FOLDER_CONTENT\n")
for d in ("home", "appdata", "localappdata", "webview", "xdg-config", "xdg-data", "xdg-cache"):
    os.makedirs(require_inside_tempfile(d, os.path.join(root, d)), exist_ok=True)
work = os.path.join(root, "work")
os.makedirs(os.path.join(work, "src"), exist_ok=True)
for rel, body in {"README.md": "# Gate fixture\n", "src/alpha.ts": "export const alpha = 1;\n", "src/beta.ts": "export const beta = 2;\n", "notes.txt": "notes\n"}.items():
    open(os.path.join(work, rel), "w", encoding="utf-8").write(body)
if os.environ.get("GATE_MCP_URL"):
    os.makedirs(os.path.join(work, ".createcode"), exist_ok=True)
    json.dump({"servers": {"remote-test": {"type": "http", "url": os.environ["GATE_MCP_URL"]}}},
              open(os.path.join(work, ".createcode", "mcp.json"), "w"))
if not os.path.isdir(os.path.join(work, ".git")): subprocess.run(["git", "init", "-q", work]); subprocess.run(["git", "-C", work, "add", "."]);
subprocess.run(["git", "-C", work, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture"])

token = secrets.token_hex(24)
api_port, ui_port = free_port(), free_port()
env = {k: v for k, v in os.environ.items() if not (k.startswith("CREATECODE_") or k.startswith("COMMANDCODE_") or k in ("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"))}
env.update({"CREATECODE_DB": os.path.join(root, "createcode.db"), "CREATECODE_USER_CONFIG": os.path.join(root, "config.json"),
            "HOME": os.path.join(root, "home"), "USERPROFILE": os.path.join(root, "home"),
            "APPDATA": os.path.join(root, "appdata"), "LOCALAPPDATA": os.path.join(root, "localappdata"),
            "XDG_CONFIG_HOME": os.path.join(root, "xdg-config"), "XDG_DATA_HOME": os.path.join(root, "xdg-data"),
            "XDG_CACHE_HOME": os.path.join(root, "xdg-cache"),
            # testing.Testing() is false for the desktop binary, so "auto" would pick the
            # real Windows Credential Manager; force the file backend inside the temp root.
            "CREATECODE_SECRETS_BACKEND": "file"})
api_env = dict(env, CREATECODE_TOKEN=token)
if os.environ.get("GATE_RATE_LIMIT"):
    # Scripted checks create sessions faster than a person; the token is still required.
    api_env["CREATECODE_RATE_LIMIT"] = os.environ["GATE_RATE_LIMIT"]
if os.environ.get("GATE_BLOCK_OUT"):
    for k in ("NO_PROXY", "no_proxy", "HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"): api_env.pop(k, None)
    api_env.update(HTTPS_PROXY="http://127.0.0.1:9", HTTP_PROXY="http://127.0.0.1:9")
if not os.environ.get("GATE_NO_KEY"):
    api_env.update(CREATECODE_BASE_URL=f"http://127.0.0.1:{fport}/v1",
                   CREATECODE_API_KEY="test-fake-provider-key", CREATECODE_MODEL=os.environ.get("GATE_MODEL", "fake-model"))
ui_env = dict(env, CREATECODE_URL=f"http://127.0.0.1:{api_port}", CREATECODE_TOKEN=token,
              CREATECODE_BROWSER_ADDR=f"127.0.0.1:{ui_port}", CREATECODE_WEBVIEW_USER_DATA=os.path.join(root, "webview"))
api = subprocess.Popen([SERVER_EXE, "--addr", f"127.0.0.1:{api_port}"], cwd=work, env=api_env,
                       stdout=open(os.path.join(OUT, "server.log"), "wb"), stderr=subprocess.STDOUT)
ui = subprocess.Popen([DESKTOP_EXE, "-browser-dev"], cwd=DESKTOP_DIR, env=ui_env,
                      stdout=open(os.path.join(OUT, "desktop.log"), "wb"), stderr=subprocess.STDOUT)

def up(port, path, auth=None):
    try:
        c = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
        c.request("GET", path, headers={"Authorization": "Bearer " + auth} if auth else {})
        s = c.getresponse().status; c.close(); return s < 500
    except OSError:
        return False
for _ in range(200):
    if up(api_port, "/health", token) and up(ui_port, "/"): break
    time.sleep(0.3)
json.dump({"ui": f"http://127.0.0.1:{ui_port}", "api_port": api_port, "fake_port": fport, "work": work, "root": root,
           "api_ok": up(api_port, "/health", token), "ui_ok": up(ui_port, "/")}, open(os.path.join(OUT, "env.json"), "w"), indent=2)
try:
    while api.poll() is None and ui.poll() is None and not os.path.exists(os.path.join(OUT, "stop")):
        time.sleep(1)
finally:
    for p in (api, ui):
        if p.poll() is None: p.terminate()
    fake.shutdown()
