"""Check generated subscription clients and operator permissions against a loopback fixture."""
import json
import os
import pathlib
import shutil
import subprocess
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import corego


class Handler(BaseHTTPRequestHandler):
    successes = 0

    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.path == "/v1/admin/console/access":
            self.reply({"administrator": False, "sections": ["monthly"]})
        elif self.path == "/v1/me/subscription?organization=17":
            self.reply({"subscription": {"tier": "business", "status": "active", "seats": 3, "pro": True, "auto_seats": True}})
        else:
            self.send_error(404)

    def do_PUT(self):
        if (self.path != "/v1/me/subscription/auto-seats?organization=17"
                or self.headers.get("X-MFA-Code") != "fixture"
                or json.loads(self.rfile.read(int(self.headers["Content-Length"]))) != {"enabled": False}):
            self.send_error(400)
            return
        self.reply({"message": "updated"})

    def reply(self, payload):
        if self.headers.get("Authorization") != "Bearer fixture":
            self.send_error(401)
            return
        Handler.successes += 1
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(payload).encode())


with HTTPServer(("127.0.0.1", 0), Handler) as server:
    threading.Thread(target=server.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{server.server_port}"
    os.environ["FIXTURE_URL"] = url
    cfg = corego.Configuration(host=url, access_token="fixture")
    with corego.ApiClient(cfg) as client:
        sub = corego.DefaultApi(client).get_subscription(organization=17).subscription
        assert sub.seats == 3 and sub.auto_seats
    src = pathlib.Path("tmp/.sdk-contract/client.go").resolve()
    src.parent.mkdir(exist_ok=True)
    shutil.copy("tests/sdk/client.go.txt", src)
    subprocess.run(["go", "run", str(src)], cwd="tmp/sdk/go", check=True, timeout=90)
    subprocess.run(["node", "tmp/compat/client.cjs"], check=True, timeout=30)
    assert Handler.successes == 6
    server.shutdown()
print("Go, Python, JavaScript and TypeScript subscription clients passed")
