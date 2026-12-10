#!/usr/bin/env python3
"""Сервер показа WebUI: консоль consolem и бакенд с одного адреса.

Открывается просто http://127.0.0.1:8000. Сервер:
  * отдаёт сборку React-консоли с пина: .run/webui/<пин из api/PIN>/ (собирает make webui-build);
  * сам отвечает на GET /config.json — настройку места {"api": "backend", "login": null}
    (../consolem/webui/INSTALL.md, «Как положить config.json»): API — адрес страницы + /backend,
    входа нет, по 401 консоль показывает уведомление (../consolem/webui/src/core/place/place.ts:11);
  * ставит страницам заголовок CSP с connect-src 'self' (../consolem/webui/INSTALL.md:73-81);
  * проксирует /backend/* на бакенд, срезая префикс /backend (поток SSE идёт без буферизации).
--old — старая консоль до дня переключения: файлы дерева ../consolem, в index.html вставляется
<meta name="consolem-api" content="backend">. consolem не меняется. Один Origin со страницей: CORS не нужен.
"""
import argparse
import http.client
import http.server
import json
import mimetypes
import posixpath
import socketserver
import sys
import urllib.parse
from pathlib import Path

META = '<meta name="consolem-api" content="backend">'
# Настройка места для показа: API — /backend от страницы, входа нет (стенд).
PLACE = {"api": "backend", "login": None}
# CSP консоли (../consolem/webui/INSTALL.md:20, :73-81): код — только со своего адреса, API — только свой Origin.
CSP = "script-src 'self'; object-src 'none'; base-uri 'none'; connect-src 'self'"
REPO = Path(__file__).resolve().parent.parent
HOP = {"connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te",
       "trailers", "transfer-encoding", "upgrade", "host", "content-length"}


class Server(socketserver.ThreadingMixIn, http.server.HTTPServer):
    daemon_threads = True
    allow_reuse_address = True


def make_handler(root: Path, backend: tuple[str, int], old: bool = False):
    """root — папка сборки React (или дерево consolem при old=True)."""
    class Handler(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, fmt, *args):
            sys.stderr.write("%s %s\n" % (self.address_string(), fmt % args))

        def route(self):
            path = urllib.parse.urlsplit(self.path).path
            if path == "/backend" or path.startswith("/backend/"):
                self.proxy()
            elif not old and path == "/config.json" and self.command in ("GET", "HEAD"):
                self.reply("application/json; charset=utf-8", (json.dumps(PLACE) + "\n").encode("utf-8"))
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
            if old and file.name == "index.html" and file.parent == root:
                text = data.decode("utf-8")
                text = text.replace("<head>", "<head>\n" + META, 1)
                data = text.encode("utf-8")
            ctype = mimetypes.guess_type(file.name)[0] or "application/octet-stream"
            if ctype.startswith("text/") or ctype in ("application/javascript", "application/json"):
                ctype += "; charset=utf-8"
            self.reply(ctype, data)

        def reply(self, ctype, data):
            self.send_response(200)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(data)))
            self.send_header("Cache-Control", "no-store")
            if not old and ctype.startswith("text/html"):
                self.send_header("Content-Security-Policy", CSP)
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
            # У 1xx, 204, 304 и ответа на HEAD тела нет (RFC 9112, 6.3): кусочное тело «0» браузер прочёл бы
            # как начало следующего ответа на том же соединении (ERR_INVALID_HTTP_RESPONSE после 304 /kinds).
            if self.command == "HEAD" or resp.status in (204, 304) or resp.status < 200:
                if self.command == "HEAD" and resp.getheader("Content-Length"):
                    self.send_header("Content-Length", resp.getheader("Content-Length"))
                self.end_headers()
                conn.close()
                return
            # Тело идёт кусками по мере прихода (поток SSE без буфера), после него соединение закрывается.
            self.send_header("Transfer-Encoding", "chunked")
            self.send_header("Connection", "close")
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


def default_build() -> Path:
    """Папка сборки пина контракта: .run/webui/<commit из api/PIN> (scripts/webui-build.sh)."""
    for line in (REPO / "api" / "PIN").read_text(encoding="utf-8").splitlines():
        if line.startswith("commit="):
            return REPO / ".run" / "webui" / line.split("=", 1)[1].strip()
    sys.exit("нет строки commit= в %s" % (REPO / "api" / "PIN"))


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--port", type=int, default=8000)
    ap.add_argument("--backend", default="127.0.0.1:18080", help="адрес бакенда (по умолчанию чередователь стенда)")
    ap.add_argument("--old", action="store_true",
                    help="старая консоль: файлы дерева --consolem и метка consolem-api (до дня переключения)")
    ap.add_argument("--consolem", default=str(REPO.parent / "consolem"), help="дерево consolem для --old")
    ap.add_argument("--build", help="папка сборки React (по умолчанию .run/webui/<пин из api/PIN>)")
    a = ap.parse_args()
    if a.old:
        root = Path(a.consolem).resolve()
        if not (root / "index.html").is_file():
            sys.exit("нет %s/index.html: укажите --consolem" % root)
    else:
        root = Path(a.build).resolve() if a.build else default_build()
        if not (root / "index.html").is_file():
            sys.exit("нет сборки консоли %s: соберите её командой make webui-build" % root)
    host, _, port = a.backend.rpartition(":")
    srv = Server(("127.0.0.1", a.port), make_handler(root, (host, int(port)), old=a.old))
    print("WebUI%s: http://127.0.0.1:%d  (%s; API → %s)" % (" (старая)" if a.old else "", a.port, root, a.backend),
          flush=True)
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
