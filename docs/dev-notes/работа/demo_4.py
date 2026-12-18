#!/usr/bin/env python3
"""Показ этапа 4 «Журнал» через HTTP на стенде NGP (tests/demo/4.md, раздел 3).

Нужен стенд make stand: экземпляры А (18081), Б (18082).
Шаги — план 4, раздел 2.1: страницы с курсором, отборы, каталог видов, аудит правки камеры с адресом, CSV.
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

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"

# Стенд (tests/stand/desired.json).
CAM = "2ef43646-90fc-5042-afb9-018acc0d6b54"     # камера «Главный вход»
DET = "5cc90fec-4e31-5d5f-819b-3be6f86277c8"     # «Детектор движения» камеры «Главный вход»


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


def reset():
    code, _, raw, ms = call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    assert code == 200, (code, raw)
    print(f"сброс → {code} за {ms / 1000:.1f} с")


def now():
    return datetime.datetime.now(datetime.timezone.utc)


def iso(dt):
    return dt.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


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
    while time.monotonic() - started < 15:
        for e in journal(base, limit=20, **{"from": iso(since)})["items"]:
            if (kind is None or e["kind"] == kind) and (device is None or e.get("deviceId") == device):
                return e, time.monotonic() - started
        time.sleep(0.1)
    raise SystemExit(f"не дождались: {what}")


def step_pages():
    print("== 1. Страницы: новые первыми, курсор читает другой экземпляр")
    reset()
    page = journal(limit=100)
    print(f"GET /journal на А → 200: записей за сутки {len(page['items'])}")
    for e in page["items"][:4]:
        print("  " + line(e))
    seen, sizes, cursor, slowest = [], [], None, 0
    while True:
        base = (A, B)[len(sizes) % 2]
        code, _, p, ms = get(base, "/journal", limit=10, **({"cursor": cursor} if cursor else {}))
        assert code == 200, (code, p)
        seen += p["items"]
        sizes.append(len(p["items"]))
        slowest = max(slowest, ms)
        cursor = p.get("nextCursor")
        if not cursor or len(sizes) >= 5:
            break
    keys = [(e["at"], e["id"]) for e in seen]
    print(f"обход по 10, А и Б по очереди: страницы {sizes}, всего {len(seen)}, самая долгая {slowest:.0f} мс")
    print(f"  повторов {len(keys) - len(set(keys))}, порядок от новых к старым: {keys == sorted(keys, reverse=True)}")


def step_filters():
    print("== 2. Отборы")
    hour = now() - datetime.timedelta(hours=1)
    cases = [("категория «Тревоги»", {"category": "alarm"}), ("камера «Главный вход»", {"deviceId": CAM}),
             ("детектор «Детектор движения»", {"deviceId": DET}),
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
    used = sorted({e["kind"] for e in journal(limit=100)["items"]})
    for k in used[:6]:
        print(f"  {k}: {labels.get(k, 'НЕТ В КАТАЛОГЕ')}")


def step_stand():
    print("== 4. Правка камеры — запись аудита с логином и адресом")
    _, _, unit, _ = get(A, f"/units/{CAM}")
    name = unit["name"]
    for new in (name + " (показ)", name):
        _, _, unit, _ = get(A, f"/units/{CAM}")
        before = {e["id"] for e in journal(B, limit=50)["items"]}
        started = time.monotonic()
        code, _, raw, ms = call(A, "PATCH", f"/units/{CAM}", {"name": new},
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
    print("== 5. CSV: пояс Asia/Tokyo, разделитель «;»")
    start = now() - datetime.timedelta(hours=1)
    since = now() - datetime.timedelta(seconds=2)
    q = urllib.parse.urlencode({"tz": "Asia/Tokyo", "lang": "ru", "delimiter": ";", "from": iso(start)})
    code, head, raw, ms = call(A, "GET", "/journal/export?" + q)
    rows = list(csv.reader(io.StringIO(raw.decode("utf-8-sig")), delimiter=";"))
    print(f"GET /journal/export → {code} за {ms:.0f} мс: {head['Content-Type']}; {head['Content-Disposition']}")
    print(f"  BOM: {raw.startswith(bytes([0xef, 0xbb, 0xbf]))}, CRLF везде: {raw.count(b'\n') == raw.count(b'\r\n')}, строк {len(rows) - 1}")
    print("  заголовок: " + ";".join(rows[0]))
    if len(rows) > 1:
        print(f"  время со смещением +09:00 во всех строках: {all(r[1].endswith('+09:00') for r in rows[1:])}")
    e, took = wait_entry("jexport", since, kind="jexport")
    print(f"запись выгрузки в журнале через {took:.2f} с: {line(e)}")
    code, head, p, _ = get(A, "/journal/export", tz="Mars/Base")
    print(f"tz=Mars/Base → {problem(code, head, p)}")


STEPS = {"pages": step_pages, "filters": step_filters, "kinds": step_kinds, "audit": step_stand,
         "stand": step_stand, "csv": step_csv}

if __name__ == "__main__":
    for name in sys.argv[1:] or ["pages", "filters", "kinds", "stand", "csv"]:
        STEPS[name]()
