#!/usr/bin/env python3
"""Показ этапа 3.1 через HTTP на поддельном NGP (tests/demo/3.1.md, раздел 3).

Нужен стенд make run2: экземпляры А (18081), Б (18082), управление подделки 21110.
Шаги — план 3.1, раздел 2.1: переименование домена, поиск в сети, остановка, добавление из найденного,
сервер 1.4 и уровень журнала, опрос адресов, лицензии. Паролей и токенов не печатает.
"""
import json
import time
import urllib.error
import urllib.request
import uuid

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"
CONTROL = "http://127.0.0.1:21110"

# Набор one-domain, те же uid, что в tests/scenarios/discovery_test.go.
DOMAIN = "10000001-0000-4000-8000-000000000000"
OFFICE = "20000001-0000-4000-8000-000000000000"    # «Сервер — Офис», 10.20.1.10
FREE = "20000013-0000-4000-8000-000000000000"      # свободный узел «Сервер — Котельная», 10.30.0.12
ARCHIVE = "50000001-0000-4000-8000-000000000000"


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


def control(body):
    req = urllib.request.Request(CONTROL + "/control/discovery", data=json.dumps(body).encode(), method="POST")
    req.add_header("Content-Type", "application/json")
    with urllib.request.urlopen(req, timeout=10) as resp:
        assert resp.status == 204, resp.status


def network(nodes, vendors, per_vendor):
    rows = []
    for n, node in enumerate(nodes):
        for v in range(vendors):
            for d in range(per_vendor):
                rows.append({
                    "domainIds": [DOMAIN], "serverIds": [node],
                    "ip": f"192.0.{100 + n}.{v * 50 + d + 1}", "port": 80,
                    "mac": f"02:A1:{n:02X}:{v:02X}:{d:02X}:01",
                    "vendor": f"Vendor{v}", "model": "Model", "support": "ok",
                })
    return rows


def reset(patch=None):
    body = {"fixture": "one-domain", "freezeClock": False}
    if patch:
        body["fixturePatch"] = patch
    code, out, ms = call(A, "POST", "/test/reset", body)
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
    print("сброс с сетью: 2 узла × 2 вендора × 2 устройства →", reset({"network": network([OFFICE, "20000004-0000-4000-8000-000000000000"], 2, 2)}))
    control({"toolMs": 1500})
    code, out, ms = call(A, "POST", f"/units/{DOMAIN}/discovery", {})
    print(f"POST на А → {code} за {ms:.0f} мс: {disc_text(out)}")
    code, out, _ = call(B, "POST", f"/units/{DOMAIN}/discovery", {})
    print(f"повторный POST на Б во время поиска → {code} {out['code']}")
    seen = []

    def grow():
        d = disc(B)
        if not seen or seen[-1] != d["total"]:
            seen.append(d["total"])
        return d["state"] == "done"
    t = wait("итог поиска", grow)
    d = disc(B)
    print(f"на Б находки по ходу: {seen}; итог через {t:.1f} с: {disc_text(d)}")
    for c in d["candidates"][:3]:
        print(f"  {c['ip']}:{c.get('port')} {c.get('vendor')} {c.get('model')} mac={c.get('mac')} сервер={str(c.get('serverId'))[:8]}")
    print(f"  … всего {d['total']}; на А те же id: {[c['id'] for c in disc(A)['candidates']] == [c['id'] for c in d['candidates']]}")


def stop():
    print("\n== 3. Остановка поиска ==")
    print("сброс с сетью: 1 узел × 3 вендора × 2 устройства →", reset({"network": network([OFFICE], 3, 2)}))
    control({"toolMs": 2000})
    ok(call(A, "POST", f"/units/{DOMAIN}/discovery", {"serverId": OFFICE}), 202)
    wait("первые находки", lambda: disc(B)["total"] > 0)
    code, out, ms = call(B, "DELETE", f"/units/{DOMAIN}/discovery")
    print(f"DELETE на Б → {code} за {ms / 1000:.1f} с: {disc_text(out)}")
    print(f"на А: {disc_text(disc(A))}")
    control({"toolMs": 100})
    ok(call(A, "POST", f"/units/{DOMAIN}/discovery", {"serverId": OFFICE}), 202)
    wait("второй поиск", lambda: disc(B)["state"] == "done")
    d = disc(B)
    ids = [c["id"] for c in d["candidates"]]
    print(f"новый поиск: {disc_text(d)}, без повторов: {len(set(ids)) == len(ids)}")
    control({"toolMs": 1000})


def take():
    print("\n== 4. Добавить камеру из найденного ==")
    print("сброс с сетью: 1 узел × 1 вендор × 2 устройства →", reset({"network": network([OFFICE], 1, 2)}))
    control({"toolMs": 100})
    ok(call(A, "POST", f"/units/{DOMAIN}/discovery", {"serverId": OFFICE}), 202)
    wait("итог", lambda: disc(A)["state"] == "done")
    c = disc(A)["candidates"][0]
    row = {"kind": "camera", "name": "Камера из поиска", "domainId": DOMAIN, "candidateId": c["id"],
           "properties": {"identifier": "990311", "archiveId": ARCHIVE, "ip": c["ip"], "port": 80, "mac": c["mac"],
                          "vendor": "ACME", "model": "Camera1", "login": "operator", "password": "camera-secret"}}
    code, out, ms = call(A, "POST", "/units", {"items": [row], "idempotencyKey": f"demo-3.1-{uuid.uuid4().hex[:12]}"})
    uid = out["done"][0]["units"][0]["uid"]
    print(f"POST /units на А с candidateId → {code} за {ms:.0f} мс, камера {uid[:8]}…")
    t = wait("находка ушла на Б", lambda: c["id"] not in [x["id"] for x in disc(B)["candidates"]])
    print(f"на Б находки нет через {t:.2f} с, осталось {disc(B)['total']}; MAC камеры на Б {unit(B, uid)['properties'].get('mac')} (находка {c['mac']})")
    control({"toolMs": 1000})


def server():
    print("\n== 5. Сервер 1.4 и уровень журнала ==")
    print("сброс →", reset())
    p = unit(B, OFFICE)["properties"]
    for k in ("version", "clientVersion", "driversPackVersion", "detectorPackVersion", "hostname", "state", "stateText", "logLevel"):
        print(f"  {k}: {p.get(k)!r}")
    before = unit(B, OFFICE)
    level = "TRACE" if p.get("logLevel") == "DEBUG" else "DEBUG"
    code, _, ms = call(A, "POST", f"/units/{OFFICE}/actions/setLogLevel", {"params": {"level": level}})
    print(f"setLogLevel {level} на А → {code} за {ms:.0f} мс")
    t = wait("logLevel на Б", lambda: (lambda u: u["properties"]["logLevel"] == level and u["version"] != before["version"])(unit(B, OFFICE)))
    print(f"на Б logLevel={level}, версия новая, через {t:.2f} с")
    code, out, _ = call(A, "POST", f"/units/{OFFICE}/actions/setLogLevel", {"params": {"level": "LOUD"}})
    print(f"setLogLevel LOUD → {code} {out['code']} field={out.get('field')}")


def probe():
    print("\n== 6. Опрос адресов (probe) ==")
    targets = [{"ip": "10.20.1.10", "port": 20111}, {"ip": "10.30.0.12", "port": 20111},
               {"ip": "10.77.0.2", "port": 20111}, {"ip": "10.77.0.3", "port": 20111}]
    code, out, ms = call(A, "POST", f"/units/{OFFICE}/actions/probe", {"params": {"targets": targets}})
    print(f"probe 4 адресов → {code} за {ms:.0f} мс")
    for t, item in zip(targets, out["result"]["items"]):
        print(f"  {t['ip']}: {item['status']}, serverId={str(item.get('serverId'))[:8]}")
    many = [{"ip": f"10.78.{i >> 8}.{i & 255}", "port": 20111} for i in range(1025)]
    code, out, _ = call(A, "POST", f"/units/{OFFICE}/actions/probe", {"params": {"targets": many}})
    print(f"probe 1025 адресов → {code} {out['code']}")


def licenses():
    print("\n== 7. Лицензии ==")
    code, out, ms = call(B, "GET", "/licenses")
    print(f"GET /licenses на Б → {code} за {ms:.0f} мс, строк {len(out['items'])}")
    for row in out["items"]:
        label = row.get("label")
        print(f"  {row['kind']}: {row['used']} из {row['total']} («{label.get('text') if isinstance(label, dict) else label}»)")
    code, out2, _ = call(B, "GET", f"/licenses?domainId={DOMAIN}")
    print(f"с domainId своего домена → {code}, те же строки: {out2['items'] == out['items']}")
    code, out3, _ = call(B, "GET", "/licenses?domainId=10000099-0000-4000-8000-000000000000")
    print(f"с чужим domainId → {code} {out3['code']}")


def webui():
    """Сброс для показа в WebUI: сеть своего набора (модели из каталога драйверов), инструмент подделки 4 с."""
    import sys
    from pathlib import Path
    net = json.loads((Path(__file__).resolve().parents[3] / "tests/acceptance/ownset/p31.json").read_text())["network"]
    print(f"сброс с сетью tests/acceptance/ownset/p31.json ({len(net)} устройства) →", reset({"network": net}))
    control({"toolMs": int(sys.argv[2]) if len(sys.argv) > 2 else 4000})


if __name__ == "__main__":
    import sys
    if sys.argv[1:2] == ["webui"]:
        webui()
        raise SystemExit
    print("сброс →", reset())
    domain()
    search()
    stop()
    take()
    server()
    probe()
    licenses()
    print("\nсброс →", reset())
