"""Check generated subscription clients and operator permissions against a loopback fixture."""
from datetime import datetime, timezone
import json
import os
import pathlib
import shutil
import subprocess
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import corego


scheduled_at = datetime(2030, 6, 15, 14, 30, tzinfo=timezone.utc)


class Handler(BaseHTTPRequestHandler):
    successes = 0

    def log_message(self, *args):
        pass

    def serve(self):
        if self.path == "/v1/admin/console/access" and self.command == "GET":
            self.reply({"administrator": False, "sections": ["monthly"]})
            return
        path = self.path.removeprefix("/v1/me/").removesuffix("?organization=17")
        if self.path != f"/v1/me/{path}?organization=17":
            self.send_error(400)
            return
        verb = self.command
        params = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}") or {}
        if verb != "GET" and path.startswith("subscription") and path != "subscription/preview":
            if self.headers.get("X-MFA-Code") != "fixture":
                self.send_error(401)
                return
        if "effective_at" in params:
            if verb != "PUT" or path != "subscription" or datetime.fromisoformat(params["effective_at"].replace("Z", "+00:00")) != scheduled_at:
                self.send_error(422)
                return
        cases = {
            ("POST", "checkout"): {"checkout_url": "https://example.invalid/sandbox"},
            ("GET", "subscription"): {"subscription": {"tier": "business", "status": "active", "seats": 3, "pro": True, "auto_seats": True}},
            ("POST", "subscription/preview"): {"preview": {"currency_code": "USD"}},
            ("PUT", "subscription"): {"change": "scheduled" if params and "effective_at" in params else "submitted"},
            ("DELETE", "subscription/schedule"): {"message": "updated"},
            ("PUT", "subscription/auto-seats"): {"message": "updated"},
            ("GET", "subscription/changes"): {"changes": [{"id": 4, "state": "submitted"}]},
            ("GET", "subscription/history"): {"history": []},
            ("POST", "subscription/pause"): {"pause": "submitted"},
            ("POST", "subscription/resume"): {"resume": "submitted"},
            ("POST", "subscription/uncancel"): {"uncancel": "submitted"},
            ("DELETE", "subscription"): {"cancel": "submitted"},
            ("GET", "payments"): {"payments": []},
            ("POST", "portal"): {"portal": "https://example.invalid/session"},
        }
        plan = path in ("checkout", "subscription/preview") or (verb == "PUT" and path == "subscription")
        if ((verb, path) not in cases or (plan and (params.get("plan") != "enterprise_annual" or params.get("seats") != 3))
                or (path == "subscription/auto-seats" and params.get("enabled") is not False)):
            self.send_error(422)
            return
        self.reply(cases[verb, path])

    do_GET = do_POST = do_DELETE = do_PUT = serve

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
        api = corego.DefaultApi(client)
        org = {"organization": 17}
        auth = {**org, "x_mfa_code": "fixture"}
        plan = {"plan": "enterprise_annual", "seats": 3}
        assert api.sandbox_checkout(**org, sandbox_checkout_request=plan).checkout_url
        sub = api.get_subscription(**org).subscription
        assert sub.seats == 3 and sub.auto_seats
        assert api.preview_plan(plan, **org).preview.currency_code == "USD"
        assert api.change_subscription(**auth, change_subscription_request=plan).change == "submitted"
        assert api.list_plan_changes(**org).changes[0].state == "submitted"
        scheduled = {**plan, "effective_at": scheduled_at}
        assert api.change_subscription(**auth, change_subscription_request=scheduled).change == "scheduled"
        api.delete_plan_schedule(**auth)
        api.configure_seat_sync(**auth, configure_seat_sync_request={"enabled": False})
        api.pause_subscription(**auth)
        api.resume_subscription(**auth)
        api.cancel_subscription(**auth)
        api.uncancel_subscription(**auth)
        api.subscription_history(**org)
        api.payments(**org)
        api.portal(**org)
    src = pathlib.Path("tmp/.sdk-contract/client.go").resolve()
    src.parent.mkdir(exist_ok=True)
    shutil.copy("tests/sdk/client.go.txt", src)
    subprocess.run(["go", "run", str(src)], cwd="tmp/sdk/go", check=True, timeout=90)
    subprocess.run(["node", "tmp/compat/client.cjs"], check=True, timeout=30)
    assert Handler.successes == 61
    server.shutdown()
print("Go, Python, JavaScript and TypeScript subscription clients passed")
