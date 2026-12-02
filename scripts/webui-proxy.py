#!/usr/bin/env python3
"""Сервер показа WebUI: страница consolem и бакенд с одного адреса.

Открывается просто http://127.0.0.1:8000 — без ?api=. Сервер:
  * отдаёт файлы соседнего репозитория consolem; в index.html вставляет
    <meta name="consolem-api" content="backend">, и WebUI берёт API по адресу страницы + /backend;
  * проксирует /backend/* на бакенд, срезая префикс /backend (поток SSE идёт без буферизации).
consolem не меняется. Один Origin с страницей: CORS не нужен.
"""
import argparse
import http.client
import http.server
import mimetypes
import posixpath
import socketserver
import sys
import urllib.parse
from pathlib import Path

META = '<meta name="consolem-api" content="backend">'
HOP = {"connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te",
       "trailers", "transfer-encoding", "upgrade", "host", "content-length"}


class Server(socketserver.ThreadingMixIn, http.server.HTTPServer):
    daemon_threads = True
    allow_reuse_address = True


def make_handler(root: Path, backend: tuple[str, int]):
    class Handler(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, fmt, *args):
            sys.stderr.write("%s %s\n" % (self.address_string(), fmt % args))

        def route(self):
            path = urllib.parse.urlsplit(self.path).path
            if path == "/backend" or path.startswith("/backend/"):
                self.proxy()
            elif self.command in ("GET", "HEAD"):
                self.static(path)
            else:
                self.send_error(405)

        do_GET = do_HEAD = do_POST = do_PUT = do_PATCH = do_DELETE = do_OPTIONS = route

        def static(self, path):
            rel = posixpath.normpath(urllib.parse.unquote(path)).lstrip("/")
            if rel in ("", "."):
                rel = "index.html"
            file = (root / rel).resolve()
            if root not in file.parents and file != root or not file.is_file():
                self.send_error(404)
                return
            data = file.read_bytes()
            if file.name == "index.html" and file.parent == root:
                text = data.decode("utf-8")
                text = text.replace("<head>", "<head>\n" + META, 1)
                data = text.encode("utf-8")
            ctype = mimetypes.guess_type(file.name)[0] or "application/octet-stream"
            if ctype.startswith("text/") or ctype in ("application/javascript", "application/json"):
                ctype += "; charset=utf-8"
            self.send_response(200)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(data)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            if self.command != "HEAD":
                self.wfile.write(data)

        def proxy(self):
            target = urllib.parse.urlsplit(self.path)
            upstream_path = target.path[len("/backend"):] or "/"
            if target.query:
                upstream_path += "?" + target.query
            length = int(self.headers.get("Content-Length") or 0)
            body = self.rfile.read(length) if length else None
            headers = {k: v for k, v in self.headers.items() if k.lower() not in HOP}
            headers["X-Forwarded-Proto"] = self.headers.get("X-Forwarded-Proto") or "http"
            headers["X-Forwarded-Host"] = self.headers.get("Host", "")
            headers["X-Forwarded-Prefix"] = self.headers.get("X-Forwarded-Prefix") or "/backend"
            conn = http.client.HTTPConnection(*backend, timeout=None)
            try:
                conn.request(self.command, upstream_path, body=body, headers=headers)
                resp = conn.getresponse()
            except OSError as e:
                conn.close()
                self.send_error(502, "бакенд %s:%d недоступен: %s" % (*backend, e))
                return
            self.send_response(resp.status)
            for k, v in resp.getheaders():
                if k.lower() not in HOP:
                    self.send_header(k, v)
            self.send_header("Transfer-Encoding", "chunked")
            self.end_headers()
            try:
                while True:
                    chunk = resp.read1(65536)
                    if not chunk:
                        break
                    self.wfile.write(b"%x\r\n%s\r\n" % (len(chunk), chunk))
                    self.wfile.flush()
                self.wfile.write(b"0\r\n\r\n")
            except (BrokenPipeError, ConnectionResetError):
                pass
            finally:
                conn.close()
                self.close_connection = True

    return Handler


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--port", type=int, default=8000)
    ap.add_argument("--backend", default="127.0.0.1:18080", help="адрес бакенда (по умолчанию чередователь стенда)")
    ap.add_argument("--consolem", default=str(Path(__file__).resolve().parent.parent.parent / "consolem"))
    a = ap.parse_args()
    root = Path(a.consolem).resolve()
    if not (root / "index.html").is_file():
        sys.exit("нет %s/index.html: укажите --consolem" % root)
    host, _, port = a.backend.rpartition(":")
    srv = Server(("127.0.0.1", a.port), make_handler(root, (host, int(port))))
    print("WebUI: http://127.0.0.1:%d  (API → %s)" % (a.port, a.backend), flush=True)
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
