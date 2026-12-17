"""Serves SearXNG on one loopback port until the parent closes standard input.

Usage: python -I run.py APP_DIR PORT
"""
import os
import sys
import threading
import types


def stop_with_parent():
    # Ends with the CreateCode server, also when that one is killed.
    while os.read(0, 4096):
        pass
    os._exit(0)


root, port = os.path.abspath(sys.argv[1]), int(sys.argv[2])
sys.path[:0] = [os.path.join(root, "src"), os.path.join(root, "libs")]

os.environ.setdefault("PATH", "")  # searx.version reads it
# Without this SearXNG runs git to find its own version.
frozen = types.ModuleType("searx.version_frozen")
frozen.VERSION_STRING = frozen.VERSION_TAG = frozen.DOCKER_TAG = "1.0.0"
frozen.GIT_URL, frozen.GIT_BRANCH = "https://github.com/searxng/searxng", "master"
sys.modules["searx.version_frozen"] = frozen

if os.name == "nt":
    # searx.valkeydb imports this POSIX module only to name the user in a log line.
    pwd = types.ModuleType("pwd")
    pwd.getpwuid = lambda uid: (_ for _ in ()).throw(KeyError(uid))
    sys.modules["pwd"] = pwd

threading.Thread(target=stop_with_parent, daemon=True).start()

from searx.webapp import app  # noqa: E402
from werkzeug.serving import WSGIRequestHandler, make_server  # noqa: E402


class QuietHandler(WSGIRequestHandler):
    def log_request(self, *args):
        """Search words stay out of the log."""


make_server("127.0.0.1", port, app, threaded=True, request_handler=QuietHandler).serve_forever()
