#!/usr/bin/env python3
"""С-К4: прогнать страницу тестов consolem с file:// или с http://127.0.0.1 против бакенда."""
import http.server, os, shutil, subprocess, sys, tempfile, threading, time, urllib.parse
from pathlib import Path
ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "tests" / "acceptance"))
import run as acc
mode, stand, tests = sys.argv[1], sys.argv[2], Path(sys.argv[3]).resolve()
cs = acc._load_check_stand(tests.parent / "api", tests)
rcv = cs.receiver()
if mode == "file":
    page = acc.stream_guard_page(tests, ROOT / ".run", acc.PAGE_QUERY)
    ok, short = cs.run_page(page, stand, rcv)
else:
    serve_root = tests.parent
    port_holder = {}
    class H(http.server.SimpleHTTPRequestHandler):
        def __init__(s, *a, **k): super().__init__(*a, directory=str(serve_root), **k)
        def do_GET(s):
            if s.path.startswith("/__page.html"):
                body = PAGE.encode(); s.send_response(200)
                s.send_header("Content-Type", "text/html; charset=utf-8"); s.send_header("Content-Length", str(len(body)))
                s.end_headers(); s.wfile.write(body); return
            super().do_GET()
        def log_message(s, *a): pass
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
    port = srv.server_address[1]
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    html = (tests / "api.html").read_text(encoding="utf-8")
    html = html.replace("<head>", f'<head>\n<base href="http://127.0.0.1:{port}/{tests.name}/">', 1)
    PAGE = html.replace(acc.HARNESS_TAG, acc.HARNESS_TAG + "\n" + acc.STREAM_GUARD, 1)
    srv_r, got, done = rcv
    to = f"http://127.0.0.1:{srv_r.server_address[1]}/report"
    url = f"http://127.0.0.1:{port}/__page.html?{acc.PAGE_QUERY}&api={urllib.parse.quote(stand, safe=':/')}&report={urllib.parse.quote(to, safe=':/')}"
    print("url", url, flush=True)
    prof = tempfile.mkdtemp(prefix="k4-")
    chrome = shutil.which("google-chrome") or shutil.which("chromium")
    b = subprocess.Popen([chrome, "--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run",
        f"--user-data-dir={prof}", "--window-size=1600,1000", "--remote-debugging-port=0", url],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    t0 = time.time(); done.wait(900); b.kill(); b.wait(); shutil.rmtree(prof, ignore_errors=True)
    ok = bool(got) and got[-1].rstrip().endswith("RESULT pass")
    short = got[-1] if got else "отчёт не пришёл"
    print(f"({time.time()-t0:.0f} с)")
full = rcv[1][-1] if rcv[1] else short
out = ROOT / ".run" / f"k4-{mode}.report.txt"; out.write_text(full)
lines = full.splitlines()
print(mode, "PASS", sum(l.startswith("PASS") for l in lines), "FAIL", sum(l.startswith("FAIL") for l in lines), lines[-1] if lines else "", "->", out)
