#!/usr/bin/env python3
"""Показ этапа 4 «Журнал» через HTTP на поддельном NGP (tests/demo/4.md, раздел 3).

Нужен стенд make run2: экземпляры А (18081), Б (18082), управление подделки 21110.
Шаги — план 4, раздел 2.1: страницы с курсором, отборы, каталог видов, аудит правки камеры, CSV, права, отказ узла.
Шаг fill (только по имени) готовит журнал к показу в WebUI: сброс набора и 600 записей аудита за последний час.
Шаг stand (только по имени) идёт на стенде NGP: запись аудита о правке камеры подделка не пишет.
Паролей и токенов не печатает.
"""
import collections
import csv
import datetime
import io
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"
CONTROL = "http://127.0.0.1:21110"

# Набор one-domain (tests/fakengp/data/one-domain.json).
CAM = "30000013-0000-4000-8000-000000000000"     # камера «Главный вход»
DET = "30000013-0073-4000-8000-000000000002"     # детектор номеров камеры «Главный вход» (В-179, 0.13.2)
NODE1 = "20000001-0000-4000-8000-000000000000"
NODE2 = "20000004-0000-4000-8000-000000000000"


def call(base, method, path, body=None, headers=None, timeout=60):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    started = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            code, head, raw = resp.status, resp.headers, resp.read()
    except urllib.error.HTTPError as e:
        code, head, raw = e.code, e.headers, e.read()
    return code, head, raw, (time.monotonic() - started) * 1000


def get(base, path, **query):
    q = urllib.parse.urlencode(query)
    code, head, raw, ms = call(base, "GET", path + ("?" + q if q else ""))
    return code, head, json.loads(raw), ms


def journal(base=A, **query):
    code, _, page, _ = get(base, "/journal", **query)
    assert code == 200, (code, page)
    return page


def control(path, body):
    code, _, raw, _ = call(CONTROL, "POST", path, body)
    assert code == 204, (path, code, raw)


def reset():
    code, _, raw, ms = call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    assert code == 200, (code, raw)
    print(f"сброс one-domain → {code} за {ms / 1000:.1f} с")


def act_as(login):
    code, _, raw, _ = call(A, "POST", "/test/act-as", {"login": login})
    assert code == 200, (code, raw)


def now():
    return datetime.datetime.now(datetime.timezone.utc)


def iso(dt):
    return dt.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def insert(node, at, login, ip=""):
    guid = str(uuid.uuid4())
    body = {"@type": "type.googleapis.com/axxonsoft.bl.events.AuditEvent", "guid": guid,
            "user": {"name": login, "friendlyName": login}, "ipAddress": ip, "operation": "AE_USER_LOGIN"}
    control("/control/journal/insert", {"node": node, "at": at.isoformat().replace("+00:00", "Z"), "event": {
        "eventType": "ET_Audit", "body": body, "subjects": ["hosts/" + node]}})
    return guid


def fill(count, start, step):
    for i in range(count):
        insert((NODE1, NODE2)[i % 2], start + i * step, ("operator", "admin", "root")[i % 3], "10.0.0.1")


def line(e):
    ip = (e.get("fields") or {}).get("ip")
    return f"{e['occurredAt'][:19]} {e['category']}/{e['kind']} «{e['text']}», автор {e['actor']}" + (f", IP {ip}" if ip else "")


def problem(code, head, p):
    s = f"{code} {p.get('code')}"
    if p.get("field"):
        s += f" field={p['field']}"
    if head.get("Retry-After"):
        s += f", Retry-After: {head['Retry-After']}"
    return s


def wait_entry(what, since, kind=None, device=None, base=B):
    started = time.monotonic()
    while time.monotonic() - started < 10:
        for e in journal(base, limit=20, **{"from": iso(since)})["items"]:
            if (kind is None or e["kind"] == kind) and (device is None or e.get("deviceId") == device):
                return e, time.monotonic() - started
        time.sleep(0.05)
    raise SystemExit(f"не дождались: {what}")


def step_pages():
    print("== 1. Страницы: новые первыми, курсор читает другой экземпляр")
    reset()
    page = journal(limit=1000)
    print(f"GET /journal на А → 200: записей набора {len(page['items'])}")
    for e in page["items"][:4]:
        print("  " + line(e))
    fill(600, now() - datetime.timedelta(minutes=50), datetime.timedelta(seconds=2))
    seen, sizes, cursor, slowest = [], [], None, 0
    while True:
        base = (A, B)[len(sizes) % 2]
        code, _, p, ms = get(base, "/journal", limit=200, **({"cursor": cursor} if cursor else {}))
        assert code == 200, (code, p)
        seen += p["items"]
        sizes.append(len(p["items"]))
        slowest = max(slowest, ms)
        cursor = p.get("nextCursor")
        if not cursor:
            break
    keys = [(e["at"], e["id"]) for e in seen]
    print(f"добавлено 600 записей двух узлов; обход по 200, А и Б по очереди: страницы {sizes}, всего {len(seen)}, "
          f"самая долгая {slowest:.0f} мс")
    print(f"  повторов {len(keys) - len(set(keys))}, порядок от новых к старым: {keys == sorted(keys, reverse=True)}, "
          f"записей без автора {sum(1 for e in seen if not e.get('actor'))}")


def step_filters():
    print("== 2. Отборы")
    reset()
    hour = now() - datetime.timedelta(hours=1)
    cases = [("категория «Тревоги»", {"category": "alarm"}), ("камера «Главный вход»", {"deviceId": CAM}),
             ("детектор номеров «Главного входа»", {"deviceId": DET}),
             ("источник cam", {"source": "cam"}), ("последний час", {"from": iso(hour)}),
             ("сутки 2020-01-01", {"from": "2020-01-01T00:00:00Z", "to": "2020-01-02T00:00:00Z"})]
    for name, q in cases:
        p = journal(limit=200, **q)
        print(f"{name} → 200: записей {len(p['items'])}, виды {dict(collections.Counter(e['kind'] for e in p['items']))}")
    for q in ({"limit": 0}, {"limit": 1001}, {"cursor": "garbage"}):
        code, head, p, _ = get(A, "/journal", **q)
        print(f"{urllib.parse.urlencode(q)} → {problem(code, head, p)}")


def step_kinds():
    print("== 3. Каталог видов")
    code, _, p, ms = get(A, "/journal/kinds")
    labels = {k["id"]: k["label"]["text"] for k in p["items"]}
    print(f"GET /journal/kinds → {code} за {ms:.0f} мс: видов {len(labels)}")
    used = sorted({e["kind"] for e in journal(limit=1000)["items"]})
    for k in used:
        print(f"  {k}: {labels.get(k, 'НЕТ В КАТАЛОГЕ')}")


def step_audit():
    print("== 4. Правка камеры: адрес клиента в вызове NGP")
    reset()
    _, _, unit, _ = get(A, f"/units/{CAM}")
    code, _, raw, _ = call(CONTROL, "POST", "/control/calls/reset")
    assert code in (200, 204), (code, raw)
    code, _, raw, ms = call(A, "PATCH", f"/units/{CAM}", {"name": "Главный вход (показ)"},
                            {"If-Match": f'"{unit["version"]}"', "X-Forwarded-For": "203.0.113.9"})
    assert code == 200, (code, raw)
    print(f"PATCH имени камеры на А с X-Forwarded-For: 203.0.113.9 → {code} за {ms:.0f} мс")
    _, _, calls, _ = get(CONTROL, "/control/calls", details=1)
    for method, address in sorted({(c["method"].rsplit("/", 1)[1], c["address"]) for c in calls["origins"]}):
        print(f"  {method}: x-ngp-request-origin-address = {address}")
    print("  запись аудита о правке пишет только настоящий NGP: шаг stand")


def step_stand():
    """Стенд NGP (docs/dev-notes/работа/demo_С_stand.sh): правка камеры и возврат имени, две записи аудита."""
    print("== 4 на стенде. Правка камеры — запись аудита с логином и адресом")
    _, _, found, _ = get(A, "/units", q="Главный вход", limit=50)
    uid = next(u["uid"] for u in found["items"] if u["kind"] == "camera")
    _, _, unit, _ = get(A, f"/units/{uid}")
    name = unit["name"]
    for new in (name + " (показ)", name):
        _, _, unit, _ = get(A, f"/units/{uid}")
        before = {e["id"] for e in journal(B, limit=50)["items"]}
        started = time.monotonic()
        code, _, raw, ms = call(A, "PATCH", f"/units/{uid}", {"name": new},
                                {"If-Match": f'"{unit["version"]}"', "X-Forwarded-For": "203.0.113.9"})
        assert code == 200, (code, raw)
        print(f"PATCH имени «{new}» на А → {code} за {ms:.0f} мс")
        while True:
            fresh = [e for e in journal(B, limit=50)["items"] if e["id"] not in before and new in e["text"]]
            if fresh:
                break
            assert time.monotonic() - started < 15, "запись аудита не появилась за 15 с"
            time.sleep(0.1)
        print(f"  GET /journal на Б через {time.monotonic() - started:.1f} с: {line(fresh[0])}")


def step_csv():
    print("== 5. CSV: пояс Asia/Tokyo, разделитель «;», защита от формул")
    reset()
    start = now() - datetime.timedelta(minutes=50)
    fill(600, start, datetime.timedelta(seconds=2))
    formula = insert(NODE1, start + datetime.timedelta(minutes=30), "=HYPERLINK(1)", "10.0.0.2")
    since = now() - datetime.timedelta(seconds=1)
    q = urllib.parse.urlencode({"tz": "Asia/Tokyo", "lang": "ru", "delimiter": ";", "from": iso(start)})
    code, head, raw, ms = call(A, "GET", "/journal/export?" + q)
    rows = list(csv.reader(io.StringIO(raw.decode("utf-8-sig")), delimiter=";"))
    print(f"GET /journal/export → {code} за {ms:.0f} мс: {head['Content-Type']}; {head['Content-Disposition']}")
    print(f"  BOM: {raw.startswith(bytes([0xef, 0xbb, 0xbf]))}, CRLF везде: {raw.count(b'\n') == raw.count(b'\r\n')}, строк {len(rows) - 1}")
    print("  заголовок: " + ";".join(rows[0]))
    print("  первая строка: " + ";".join(rows[1]))
    print(f"  время со смещением +09:00 во всех строках: {all(r[1].endswith('+09:00') for r in rows[1:])}")
    print(f"  логин «=HYPERLINK(1)» в столбце «{rows[0][8]}»: {next(r[8] for r in rows if r[0] == formula)}")
    e, took = wait_entry("jexport", since, kind="jexport")
    first = journal(A, limit=1)["items"][0]
    print(f"запись выгрузки в журнале через {took:.2f} с: {line(e)}; первая в списке: {first['id'] == e['id']}, "
          f"в файле: {e['id'] in {r[0] for r in rows}}")
    code, head, p, _ = get(A, "/journal/export", tz="Mars/Base")
    print(f"tz=Mars/Base → {problem(code, head, p)}")


def step_rights():
    print("== 6. Права")
    reset()
    full = journal(limit=1000)["items"]
    act_as("commissioning")
    for path in ("/journal", "/journal/kinds", "/journal/export"):
        code, head, p, _ = get(B, path)
        print(f"commissioning, без права журнала: GET {path} → {problem(code, head, p)}")
    act_as("olga")
    part = journal(B, limit=1000)["items"]
    seen = {e["id"] for e in part}
    print(f"olga, доступ не ко всем камерам: записей {len(part)} из {len(full)}; скрыты:")
    for e in full:
        if e["id"] not in seen:
            print("  " + line(e))
    audit = [e for e in full if e["category"] == "audit"]
    print(f"  аудит виден: {sum(1 for e in audit if e['id'] in seen)} из {len(audit)}")
    reset()


def step_outage():
    print("== 7. Отказ узла")
    reset()
    window = now() - datetime.timedelta(minutes=50)
    q = {"from": iso(window - datetime.timedelta(seconds=1)), "limit": 100}
    # NGP называет недоступные AP только у отбора с AP, поэтому отбор — по камере (T-Полнота, journal_test.go).
    for n in (NODE1, NODE2):
        control("/control/journal/node-failure", {"node": n, "after": 0})
    code, head, p, _ = get(A, "/journal", deviceId=CAM, **q)
    print(f"узел отказал во время чтения → {problem(code, head, p)}: {p['message']}")
    # Отказ узла снимает только сброс набора.
    reset()
    ids = {n: {insert(n, window + datetime.timedelta(seconds=i), "operator") for i in range(20)} for n in (NODE1, NODE2)}
    control("/control/node-offline", {"node": NODE2, "offline": True})
    try:
        started, codes = time.monotonic(), []
        while True:
            code, _, p, _ = get(A, "/journal", **q)
            codes.append(code)
            got = {e["id"] for e in p.get("items", [])}
            if code == 200 and not got & ids[NODE2]:
                break
            assert time.monotonic() - started < 10, "узел не стал недоступен за 10 с"
            time.sleep(0.1)
        print(f"узел 2 без связи до чтения → 200 через {time.monotonic() - started:.1f} с после отказа: "
              f"узел 1 — {len(got & ids[NODE1])} из 20, узел 2 — 0 из 20 (К-54)")
    finally:
        control("/control/node-offline", {"node": NODE2, "offline": False})
    reset()


def step_fill():
    """Журнал для показа в WebUI."""
    reset()
    fill(600, now() - datetime.timedelta(minutes=50), datetime.timedelta(seconds=2))
    print(f"журнал для WebUI: записей {len(journal(limit=1000)['items'])}")


STEPS = {"pages": step_pages, "filters": step_filters, "kinds": step_kinds, "audit": step_audit, "csv": step_csv,
         "rights": step_rights, "outage": step_outage}

if __name__ == "__main__":
    for name in sys.argv[1:] or list(STEPS):
        {**STEPS, "fill": step_fill, "stand": step_stand}[name]()
