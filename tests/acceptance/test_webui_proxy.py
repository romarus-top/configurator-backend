import http.client
import importlib.util
import json
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

REPO = Path(__file__).parents[2]
SCRIPT = REPO / "scripts/webui-proxy.py"


def load_proxy():
    spec = importlib.util.spec_from_file_location("webui_proxy", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class Backend(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    forwarded = None
    path_seen = None
    release = threading.Event()

    def do_GET(self):
        type(self).forwarded = self.headers
        type(self).path_seen = self.path
        if self.path.startswith("/events"):
            # Поток SSE: первое событие сразу, второе — только после release. Прокси не должен копить первое.
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(b"data: one\n\n")
            self.wfile.flush()
            type(self).release.wait(5)
            self.wfile.write(b"data: two\n\n")
            self.wfile.flush()
            self.close_connection = True
            return
        if self.path.startswith("/kinds"):
            # 304 по If-None-Match (internal/httpapi/kinds.go): у ответа нет тела.
            self.send_response(304)
            self.send_header("ETag", '"k1"')
            self.end_headers()
            return
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *_):
        pass


class WebUIProxyTest(unittest.TestCase):
    def start(self, root, old=False):
        module = load_proxy()
        backend = HTTPServer(("127.0.0.1", 0), Backend)
        proxy = module.Server(("127.0.0.1", 0), module.make_handler(root, ("127.0.0.1", backend.server_port), old=old))
        for server in (backend, proxy):
            threading.Thread(target=server.serve_forever, daemon=True).start()

        def stop():
            Backend.release.set()
            for server in (proxy, backend):
                server.shutdown()
                server.server_close()

        self.addCleanup(stop)
        return module, proxy.server_port

    def get(self, port, path):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
        conn.request("GET", path)
        response = conn.getresponse()
        body = response.read()
        conn.close()
        return response, body

    def build_dir(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        (root / "index.html").write_text("<!doctype html><html><head><title>c</title></head></html>", encoding="utf-8")
        (root / "assets").mkdir()
        (root / "assets/app.js").write_text("console.log(1)", encoding="utf-8")
        return root

    def test_forwarded_headers(self):
        _, port = self.start(self.build_dir())
        response, _ = self.get(port, "/backend/exports/example?x=1")
        self.assertEqual(response.status, 200)
        self.assertEqual(Backend.path_seen, "/exports/example?x=1")
        headers = Backend.forwarded
        self.assertEqual(headers.get("X-Forwarded-Prefix"), "/backend")
        self.assertEqual(headers.get("X-Forwarded-Proto"), "http")
        self.assertTrue(headers.get("X-Forwarded-Host"))

    def test_config_json(self):
        module, port = self.start(self.build_dir())
        response, body = self.get(port, "/config.json")
        self.assertEqual(response.status, 200)
        self.assertTrue(response.getheader("Content-Type").startswith("application/json"))
        self.assertEqual(json.loads(body), {"api": "backend", "login": None})
        self.assertEqual(json.loads(body), module.PLACE)

    def test_build_files_and_csp(self):
        module, port = self.start(self.build_dir())
        response, body = self.get(port, "/")
        self.assertEqual(response.status, 200)
        self.assertNotIn(b"consolem-api", body)
        csp = response.getheader("Content-Security-Policy")
        self.assertEqual(csp, module.CSP)
        self.assertIn("connect-src 'self'", csp)
        self.assertIn("script-src 'self'", csp)
        response, body = self.get(port, "/assets/app.js")
        self.assertEqual(response.status, 200)
        self.assertEqual(body, b"console.log(1)")
        response, _ = self.get(port, "/../api/PIN")
        self.assertEqual(response.status, 404)

    def test_sse_not_buffered(self):
        Backend.release.clear()
        _, port = self.start(self.build_dir())
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
        conn.request("GET", "/backend/events")
        response = conn.getresponse()
        self.assertEqual(response.status, 200)
        # Первое событие приходит, пока бакенд ещё держит поток.
        self.assertEqual(response.read1(64), b"data: one\n\n")
        Backend.release.set()
        rest = response.read()
        conn.close()
        self.assertIn(b"data: two", rest)

    def test_not_modified_has_no_body(self):
        # 304 без тела: иначе браузер читает остаток как начало следующего ответа на том же соединении
        # (ERR_INVALID_HTTP_RESPONSE в смоуке React-консоли). Два запроса подряд на одном соединении.
        _, port = self.start(self.build_dir())
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
        conn.request("GET", "/backend/kinds", headers={"If-None-Match": '"k1"'})
        response = conn.getresponse()
        self.assertEqual(response.status, 304)
        self.assertIsNone(response.getheader("Transfer-Encoding"))
        self.assertEqual(response.read(), b"")
        self.assertEqual(response.getheader("ETag"), '"k1"')
        conn.request("GET", "/config.json")
        second = conn.getresponse()
        self.assertEqual(second.status, 200)
        second.read()
        conn.close()

    def test_old_mode_meta(self):
        root = self.build_dir()
        _, port = self.start(root, old=True)
        response, body = self.get(port, "/")
        self.assertIn(b'<meta name="consolem-api" content="backend">', body)
        self.assertIsNone(response.getheader("Content-Security-Policy"))
        response, _ = self.get(port, "/config.json")
        self.assertEqual(response.status, 404)

    def test_missing_build_message(self):
        with tempfile.TemporaryDirectory() as tmp:
            proc = subprocess.run([sys.executable, str(SCRIPT), "--port", "0", "--build", tmp],
                                  capture_output=True, text=True, timeout=10)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("make webui-build", proc.stderr)


if __name__ == "__main__":
    unittest.main()
