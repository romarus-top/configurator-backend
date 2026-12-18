#!/usr/bin/env python3
"""Показ этапа 3.1 через HTTP на стенде NGP (tests/demo/3.1.md, раздел 3).

Нужен стенд make stand: экземпляры А (18081), Б (18082).
Шаги — план 3.1, раздел 2.1: переименование домена, поиск в сети, остановка,
сервер 1.4 и уровень журнала, опрос адресов, лицензии. Паролей и токенов не печатает.
"""
import json
import time
import urllib.error
import urllib.request

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"

# Стенд (tests/stand/desired.json).
DOMAIN = "a5a2262b-e5d0-57de-800d-78e22220b623"
OFFICE = "140d9fa4-b741-5ab1-8cde-c8c5438b74fb"    # «Node1»
FREE = "ced8cdc7-a58d-5707-a2d1-0182e98a2377"      # свободный узел «Node3»


def call(base, method, path, body=None, headers=None, timeout=60):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    started = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            code, payload = resp.status, resp.read()
    except urllib.error.HTTPError as e:
        code, payload = e.code, e.read()
    ms = (time.monotonic() - started) * 1000
    return code, json.loads(payload) if payload else None, ms


def ok(result, *codes):
    assert result[0] in codes, result[:2]
    return result[1]


def unit(base, uid):
    return ok(call(base, "GET", "/units/" + uid), 200)


def wait(what, check, deadline=20.0):
    started = time.monotonic()
    while time.monotonic() - started < deadline:
        if check():
            return time.monotonic() - started
        time.sleep(0.05)
    raise SystemExit(f"не дождались: {what}")


def reset():
    code, out, ms = call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    assert code == 200, (code, out)
    return f"{code} за {ms / 1000:.1f} с"


def disc(base):
    return ok(call(base, "GET", f"/units/{DOMAIN}/discovery?limit=100"), 200)


def disc_text(d):
    return f"state={d['state']}, progress={d.get('progress')}, находок {d.get('total', len(d.get('candidates') or []))}"


def domain():
    print("\n== 1. Домен: переименование ==")
    before = unit(A, DOMAIN)
    name = "Домен показа 3.1"
    code, out, ms = call(A, "PATCH", "/units/" + DOMAIN, {"name": "  " + name + "  "}, {"If-Match": f'"{before["version"]}"'})
    print(f"«{before['name']}» → PATCH на А {{name: «  {name}  »}} → {code} за {ms:.0f} мс, имя «{out['name']}»")
    t = wait("имя на Б", lambda: unit(B, DOMAIN)["name"] == name)
    print(f"на Б «{name}» через {t:.2f} с")
    cur = unit(A, DOMAIN)
    for bad, label in (("   ", "пустое"), ("д" * 101, "101 знак")):
        code, out, _ = call(A, "PATCH", "/units/" + DOMAIN, {"name": bad}, {"If-Match": f'"{cur["version"]}"'})
        print(f"имя {label} → {code} {out['code']} field={out.get('field')}")


def search():
    print("\n== 2. Поиск в сети домена ==")
    call(A, "DELETE", f"/units/{DOMAIN}/discovery")
    time.sleep(0.5)
    code, out, ms = call(A, "POST", f"/units/{DOMAIN}/discovery", {"serverId": OFFICE})
    print(f"POST на А → {code} за {ms:.0f} мс: {disc_text(out)}")
    code2, out2, _ = call(B, "POST", f"/units/{DOMAIN}/discovery", {"serverId": OFFICE})
    print(f"повторный POST на Б во время поиска → {code2} {out2.get('code')}")
    code, out, ms = call(B, "DELETE", f"/units/{DOMAIN}/discovery")
    if code == 204 or not isinstance(out, dict) or "state" not in out:
        out = disc(B)
    print(f"DELETE (остановка) на Б → {code} за {ms / 1000:.1f} с: {disc_text(out)}")


def server():
    print("\n== 3. Сервер 1.4 и уровень журнала ==")
    p = unit(B, OFFICE)["properties"]
    for k in ("version", "clientVersion", "driversPackVersion", "detectorPackVersion", "hostname", "state", "stateText", "logLevel"):
        print(f"  {k}: {p.get(k)!r}")
    before = unit(B, OFFICE)
    level = "TRACE" if p.get("logLevel") == "DEBUG" else "DEBUG"
    code, _, ms = call(A, "POST", f"/units/{OFFICE}/actions/setLogLevel", {"params": {"level": level}})
    print(f"setLogLevel {level} на А → {code} за {ms:.0f} мс")
    t = wait("logLevel на Б", lambda: (lambda u: u["properties"]["logLevel"] == level and u["version"] != before["version"])(unit(B, OFFICE)))
    print(f"на Б logLevel={level}, версия новая, через {t:.2f} с")
    code, out, _ = call(A, "POST", f"/units/{OFFICE}/actions/setLogLevel", {"params": {"level": "INFO"}})
    print(f"возврат INFO → {code}")
    code, out, _ = call(A, "POST", f"/units/{OFFICE}/actions/setLogLevel", {"params": {"level": "LOUD"}})
    print(f"setLogLevel LOUD → {code} {out['code']} field={out.get('field')}")


def probe():
    print("\n== 4. Опрос адресов (probe) ==")
    targets = [{"ip": "127.0.0.1", "port": 11923}, {"ip": "192.168.1.51", "port": 11923}, {"ip": "10.77.0.2", "port": 20111}]
    code, out, ms = call(A, "POST", f"/units/{OFFICE}/actions/probe", {"params": {"targets": targets}})
    print(f"probe {len(targets)} адресов → {code} за {ms:.0f} мс")
    for t, item in zip(targets, out["result"]["items"]):
        print(f"  {t['ip']}:{t['port']}: {item['status']}, serverId={str(item.get('serverId'))[:8]}")
    many = [{"ip": f"10.78.{i >> 8}.{i & 255}", "port": 20111} for i in range(1025)]
    code, out, _ = call(A, "POST", f"/units/{OFFICE}/actions/probe", {"params": {"targets": many}})
    print(f"probe 1025 адресов → {code} {out['code']}")


def licenses():
    print("\n== 5. Лицензии ==")
    code, out, ms = call(B, "GET", "/licenses")
    print(f"GET /licenses на Б → {code} за {ms:.0f} мс, строк {len(out['items'])}")
    for row in out["items"]:
        label = row.get("label")
        print(f"  {row['kind']}: {row['used']} из {row['total']} («{label.get('text') if isinstance(label, dict) else label}»)")
    code, out2, _ = call(B, "GET", f"/licenses?domainId={DOMAIN}")
    print(f"с domainId своего домена → {code}, те же строки: {out2['items'] == out['items']}")
    code, out3, _ = call(B, "GET", "/licenses?domainId=10000099-0000-4000-8000-000000000000")
    print(f"с чужим domainId → {code} {out3['code']}")


if __name__ == "__main__":
    print("сброс →", reset())
    domain()
    search()
    server()
    probe()
    licenses()
    print("\nсброс →", reset())
