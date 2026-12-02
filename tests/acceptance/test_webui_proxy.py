import http.client
import importlib.util
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path


class Backend(BaseHTTPRequestHandler):
    forwarded = None

    def do_GET(self):
        type(self).forwarded = self.headers
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *_):
        pass


class WebUIProxyTest(unittest.TestCase):
    def test_forwarded_headers(self):
        spec = importlib.util.spec_from_file_location("webui_proxy", Path(__file__).parents[2] / "scripts/webui-proxy.py")
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        backend = HTTPServer(("127.0.0.1", 0), Backend)
        proxy = module.Server(("127.0.0.1", 0), module.make_handler(Path(__file__).parents[2], ("127.0.0.1", backend.server_port)))
        threads = [threading.Thread(target=backend.serve_forever, daemon=True), threading.Thread(target=proxy.serve_forever, daemon=True)]
        for thread in threads:
            thread.start()
        try:
            conn = http.client.HTTPConnection("127.0.0.1", proxy.server_port, timeout=3)
            conn.request("GET", "/backend/exports/example")
            response = conn.getresponse()
            response.read()
            conn.close()
            self.assertEqual(response.status, 200)
            headers = Backend.forwarded
            self.assertEqual(headers.get("X-Forwarded-Prefix"), "/backend")
            self.assertEqual(headers.get("X-Forwarded-Proto"), "http")
            self.assertTrue(headers.get("X-Forwarded-Host"))
        finally:
            proxy.shutdown()
            backend.shutdown()
            proxy.server_close()
            backend.server_close()


if __name__ == "__main__":
    unittest.main()
