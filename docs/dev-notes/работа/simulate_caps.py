#!/usr/bin/env python3
"""Прогон тестов API consolem против «бакенда с урезанными capabilities» — модель прототипа.

Поднимает образец стенда consolem (node tools/serve_api.mjs, данные — эталонный набор), перед ним
ставит прокси, который ведёт себя как бакенд прототипа:
  - GET /reference — тот же ответ, но capabilities.operations и features заменены заданными,
    а в sections оставлены разделы, операции которых заданы (как у бакенда, internal/caps);
  - операция контракта вне заданного списка — 404 NO_ROUTE (Problem), как требует BACKEND.md;
  - служебные /test/* и объявленные операции — проходят к образцу как есть.
Затем открывает в headless Chrome с диска tests/api.html?api=<прокси>&fixture=…&clock=… и сохраняет
полный отчёт страницы (все строки PASS/FAIL/SKIP), а не только хвост, как tools/check_stand.py.

Ничего в consolem не меняет: читает openapi.json, запускает его serve_api.mjs и страницу тестов.

Запуск из корня репозитория:
  python3 docs/dev-notes/работа/simulate_caps.py [--consolem ../consolem] [--ops getMe,getReference,stream]
         [--features ""] [--implements domain:vms.discovery/1] [--kind-caps domain:create,domain:delete]
         [--create-roots domain] [--fixture one-domain] [--clock real]
         [--out docs/dev-notes/работа/simulate_caps.<имя>.out.txt]

--implements, --kind-caps и --create-roots дополняют ответ GET /kinds: профиль, UnitKind.capabilities
и createParents:[null] у названных видов.
Они нужны потому, что условия implements:/profile:/cap: тесты читают из /kinds, а не из /reference.
В каждый POST /test/reset прокси добавляет fixturePatch с заданными reference.capabilities и kinds:
это открывает операции и в маршрутизаторе образца, а не только во внешнем /reference.
"""
import argparse
import http.client
import http.server
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse

ap = argparse.ArgumentParser()
ap.add_argument("--consolem", default="../consolem")
ap.add_argument("--ops", default="getMe,getReference,stream")
ap.add_argument("--features", default="")
ap.add_argument("--rule-features", default=None)
ap.add_argument("--rule-catalog", default=None)
ap.add_argument("--implements", default="")
ap.add_argument("--kind-caps", default="")
ap.add_argument("--create-roots", default="")
ap.add_argument("--fixture", default="one-domain")
ap.add_argument("--clock", default="real")
ap.add_argument("--out", required=True)
ap.add_argument("--wait", type=int, default=900)
A = ap.parse_args()
ROOT = os.path.abspath(A.consolem)
OPS = [x for x in A.ops.split(",") if x]
FEATURES = [x for x in A.features.split(",") if x]
RULE_FEATURES = None if A.rule_features is None else [x for x in A.rule_features.split(",") if x]
IMPLEMENTS = [x.split(":", 1) for x in A.implements.split(",") if x]
KIND_CAPS = [x.split(":", 1) for x in A.kind_caps.split(",") if x]
CREATE_ROOTS = [x for x in A.create_roots.split(",") if x]
fixture_path = os.path.join(ROOT, "api/fixtures", A.fixture + ".json")
# Ревизия consolem в шапке отчёта: храповик сравнивает базы только того же пина (план 0.11.1, Т2).
REV = subprocess.run(["git", "-C", ROOT, "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip() or "unknown"
fixture = json.load(open(fixture_path, encoding="utf-8"))
# --rule-catalog FILE: справочник правил прототипа (3.3, П-33-3). reference.* заменяет одноимённые
# списки Reference, если тест не задал их своим fixturePatch. kinds.<вид>.events — события-триггеры
# вида: остальные события остаются в виде с rule: false (механизм C/tests/api-rules.js:405-410).
# kinds.<вид>.ruleActions — действия правил вида: ruleOnly вне списка удаляется, у остальных снимается
# ruleAction. Виды вне файла не меняются.
RULE_CATALOG = json.load(open(A.rule_catalog, encoding="utf-8")) if A.rule_catalog else None


def catalog_kinds(items):
    for item in items:
        spec = (RULE_CATALOG or {}).get("kinds", {}).get(item.get("kind"))
        if spec is None:
            continue
        if "events" in spec:
            evs = []
            for e in item.get("events") or []:
                if e.get("id") not in spec["events"]:
                    e = dict(e, rule=False)
                evs.append(e)
            item["events"] = evs
        if "ruleActions" in spec:
            acts = []
            for a in item.get("actions") or []:
                if a.get("ruleAction") and a.get("id") not in spec["ruleActions"]:
                    if a.get("ruleOnly"):
                        continue
                    a = dict(a)
                    a.pop("ruleAction", None)
                acts.append(a)
            item["actions"] = acts
    return items


def model_kinds(items, base=False):
    items = json.loads(json.dumps(items))
    if base and RULE_CATALOG:
        catalog_kinds(items)
    for item in items:
        for kind, profile in IMPLEMENTS:
            if item.get("kind") == kind and profile not in item.setdefault("implements", []):
                item["implements"].append(profile)
        for kind, cap in KIND_CAPS:
            if item.get("kind") == kind and cap not in item.setdefault("capabilities", []):
                item["capabilities"].append(cap)
        if item.get("kind") in CREATE_ROOTS:
            item["createParents"] = [None]
    return items


MODEL_KINDS = model_kinds(fixture.get("kinds", []), base=True)
SECTION_NEEDS = {
    "objects": [["listKinds", "listUnits", "getTreeChildren"]],
    "automation": [["listRules"]],
    "access": [["getAccess"]],
    "settings": [["getSettings"]],
    "journal": [["listJournal"]],
    "vms.export": [["createExport"], ["listExports"]],
}

spec = json.load(open(os.path.join(ROOT, "api/openapi.json"), encoding="utf-8"))
ROUTES = []  # (method, regex, operationId, test)
for path, item in spec["paths"].items():
    for m, o in item.items():
        if m not in ("get", "post", "put", "patch", "delete"):
            continue
        rx = re.compile("^" + re.sub(r"\{\w+\}", "[^/]+", path) + "$")
        ROUTES.append((m.upper(), rx, o["operationId"], "test-support" in (o.get("tags") or []), path.count("{")))
ROUTES.sort(key=lambda r: r[4])  # литеральные пути раньше шаблонных, как в api/server.js


def op_of(method, path):
    for m, rx, oid, test, _ in ROUTES:
        if m == method and rx.match(path):
            return oid, test
    return None, False


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


UP = free_port()
STATS = {"no_route": {}, "passed": {}}


class Proxy(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def _cors(self):
        self.send_header("Access-Control-Allow-Origin", self.headers.get("Origin") or "*")
        self.send_header("Access-Control-Allow-Credentials", "true")
        self.send_header("Access-Control-Expose-Headers", "ETag, Location, Retry-After, Content-Disposition")
        self.send_header("Vary", "Origin")

    def _send(self, status, body, ctype):
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self._cors()
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _handle(self):
        path = urllib.parse.urlsplit(self.path).path
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""
        if self.command == "POST" and path == "/test/reset":
            body = json.loads(raw or b"{}")
            patch = body.setdefault("fixturePatch", {})
            reference = patch.setdefault("reference", {})
            reference["capabilities"] = {"operations": OPS, "features": FEATURES}
            if RULE_FEATURES is not None and "ruleFeatures" not in reference:
                reference["ruleFeatures"] = RULE_FEATURES
            test_ref = set(reference)
            for k, v in ((RULE_CATALOG or {}).get("reference") or {}).items():
                if k not in test_ref:
                    reference[k] = v
            if IMPLEMENTS or KIND_CAPS or CREATE_ROOTS or RULE_CATALOG:
                patch["kinds"] = MODEL_KINDS if "kinds" not in patch else model_kinds(patch["kinds"])
            raw = json.dumps(body, ensure_ascii=False).encode("utf-8")
        if self.command != "OPTIONS":
            oid, test = op_of(self.command, path)
            if oid and not test and oid not in OPS:
                STATS["no_route"][oid] = STATS["no_route"].get(oid, 0) + 1
                return self._send(404, {"code": "NO_ROUTE", "message": f"{self.command} {path}: {oid} нет в capabilities"}, "application/problem+json")
            if oid:
                STATS["passed"][oid] = STATS["passed"].get(oid, 0) + 1
        conn = http.client.HTTPConnection("127.0.0.1", UP, timeout=3600)
        headers = {k: v for k, v in self.headers.items() if k.lower() not in ("host", "content-length", "connection")}
        if raw:
            headers["Content-Length"] = str(len(raw))
        conn.request(self.command, self.path, body=raw or None, headers=headers)
        res = conn.getresponse()
        ctype = res.getheader("Content-Type") or ""
        if self.command == "GET" and path == "/reference" and res.status == 200:
            body = json.loads(res.read())
            body["capabilities"]["operations"] = OPS
            body["capabilities"]["features"] = FEATURES
            if RULE_FEATURES is not None and body.get("ruleFeatures") == fixture["reference"].get("ruleFeatures"):
                body["ruleFeatures"] = RULE_FEATURES
            # С 0.27.0 (обязательно с 0.32.0) раздел приложения объявляют, только если система
            # выполняет его операции (описание Capabilities.sections); так же делает бакенд (internal/caps).
            if "sections" in body["capabilities"]:
                body["capabilities"]["sections"] = [
                    s for s in body["capabilities"]["sections"]
                    if any(all(op in OPS for op in need) for need in SECTION_NEEDS.get(s.get("id"), []))
                ]
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            self.send_response(200)
            for k, v in res.getheaders():
                if k.lower() not in ("content-length", "transfer-encoding", "connection"):
                    self.send_header(k, v)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        if self.command == "GET" and path == "/kinds" and res.status == 200 and (IMPLEMENTS or KIND_CAPS or CREATE_ROOTS):
            # Справочник --rule-catalog уже лёг в набор через fixturePatch сброса; здесь не повторяем.
            body = json.loads(res.read())
            for item in body.get("items", []):
                for kind, profile in IMPLEMENTS:
                    if item.get("kind") == kind and profile not in item.setdefault("implements", []):
                        item["implements"].append(profile)
                for kind, cap in KIND_CAPS:
                    if item.get("kind") == kind and cap not in item.setdefault("capabilities", []):
                        item["capabilities"].append(cap)
                if item.get("kind") in CREATE_ROOTS:
                    item["createParents"] = [None]
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            self.send_response(200)
            for k, v in res.getheaders():
                if k.lower() not in ("content-length", "transfer-encoding", "connection"):
                    self.send_header(k, v)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        self.send_response(res.status)
        stream = "text/event-stream" in ctype
        for k, v in res.getheaders():
            if k.lower() in ("content-length", "transfer-encoding", "connection"):
                continue
            self.send_header(k, v)
        if stream:
            self.send_header("Connection", "close")
            self.end_headers()
            self.close_connection = True
            try:
                while True:
                    chunk = res.read1(65536)
                    if not chunk:
                        break
                    self.wfile.write(chunk)
                    self.wfile.flush()
            except (BrokenPipeError, ConnectionResetError):
                pass
            return
        data = res.read()
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = do_OPTIONS = _handle


class Threaded(http.server.ThreadingHTTPServer):
    daemon_threads = True


def receiver():
    got, done = [], threading.Event()

    class H(http.server.BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def do_OPTIONS(self):
            self.send_response(204)
            self.send_header("Access-Control-Allow-Origin", self.headers.get("Origin") or "*")
            self.send_header("Access-Control-Allow-Methods", "POST")
            self.send_header("Access-Control-Allow-Headers", "Content-Type")
            self.end_headers()

        def do_POST(self):
            got.append(self.rfile.read(int(self.headers.get("Content-Length", 0))).decode("utf-8"))
            self.send_response(204)
            self.send_header("Access-Control-Allow-Origin", self.headers.get("Origin") or "*")
            self.end_headers()
            done.set()

    srv = Threaded(("127.0.0.1", 0), H)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv, got, done


node = subprocess.Popen(["node", os.path.join(ROOT, "tools/serve_api.mjs"), str(UP), "--fixture", A.fixture], cwd=ROOT,
                        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
proxy = Threaded(("127.0.0.1", 0), Proxy)
threading.Thread(target=proxy.serve_forever, daemon=True).start()
rsrv, got, done = receiver()
time.sleep(1.5)
stand = f"http://127.0.0.1:{proxy.server_address[1]}"
report = f"http://127.0.0.1:{rsrv.server_address[1]}/report"
url = ("file://" + os.path.join(ROOT, "tests/api.html") + "?" +
       urllib.parse.urlencode({"fixture": A.fixture, "clock": A.clock, "api": stand, "report": report}))
profile = tempfile.mkdtemp(prefix="sim-caps-")
chrome = shutil.which("google-chrome") or shutil.which("chromium")
browser = subprocess.Popen([chrome, "--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run",
                            "--allow-file-access-from-files", f"--user-data-dir={profile}", "--window-size=1600,1000", url],
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
started = time.time()
try:
    done.wait(A.wait)
finally:
    browser.kill()
    browser.wait()
    node.kill()
    shutil.rmtree(profile, ignore_errors=True)

text = got[-1] if got else "RESULT нет отчёта"
lines = text.splitlines()
count = {k: sum(1 for l in lines if l.startswith(k)) for k in ("PASS", "FAIL", "SKIP")}
with open(A.out, "w", encoding="utf-8") as f:
    f.write(f"# simulate_caps.py: consolem {ROOT} rev={REV}; ops={OPS}; features={FEATURES}; ruleFeatures={RULE_FEATURES}; ruleCatalog={A.rule_catalog}; fixture={A.fixture}; clock={A.clock}\n")
    f.write(f"# дополнения /kinds: implements={IMPLEMENTS}; capabilities={KIND_CAPS}; createRoots={CREATE_ROOTS}\n")
    f.write(f"# строк PASS {count['PASS']}, FAIL {count['FAIL']}, SKIP {count['SKIP']}; {time.time() - started:.0f} с\n")
    f.write(f"# прокси ответил NO_ROUTE на операции ({len(STATS['no_route'])}): {', '.join(sorted(STATS['no_route']))}\n")
    f.write(f"# прокси пропустил к образцу ({len(STATS['passed'])}): {', '.join(sorted(STATS['passed']))}\n")
    f.write(text + "\n")
print(f"PASS {count['PASS']} FAIL {count['FAIL']} SKIP {count['SKIP']} -> {A.out}")
for l in lines:
    if l.startswith("PASS") or l.startswith("INFO") or l.startswith("Тесты API") or l.startswith("RESULT"):
        print(l[:220])
