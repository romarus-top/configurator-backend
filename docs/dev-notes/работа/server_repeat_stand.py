#!/usr/bin/env python3
"""Разбор строки стенда «Серверы: повтор операции с тем же idempotencyKey» (после СП, 2026-11-28).

ЗАПИСЬ на стенд: Node3 принимается в домен через бакенд, затем POST /test/reset его исключает
(reconcileNodes, internal/standreset/objects.go:303). В конце — сброс и ожидание Node3 нераспределённым.
Запуск — только при поднятых A и B на стенде:
    STAND_CMD="python3 docs/dev-notes/работа/server_repeat_stand.py" scripts/accept-stand.sh

Аргумент N (необязательный) — ещё N кругов «приём, сброс, опрос списка серверов».
Шаги повторяют ход тестов 75 → 77 (../consolem/tests/api-domains.js:142-182 в копии .run/stand-c):
1. сброс, тело теста 77 на чистом стенде (эталон: ожидаем 200 и тот же ответ);
2. сброс сразу после приёма Node3 — тот же POST /operations через ~0,1 с, как в прогоне 143452Z;
3. опрос списка серверов A после сброса: где Node3 и с какой версией.
"""
import json
import sys
import time
import urllib.error
import urllib.request
import uuid

A = "http://127.0.0.1:18081"
NODE3 = "ced8cdc7-a58d-5707-a2d1-0182e98a2377"
FIXTURE_VERSION = "1ed257c5e57dff8f"  # версия Node3 в наборе .run/stand-c (one-domain)
T0 = time.monotonic()


def ts():
    return f"{time.monotonic() - T0:7.2f}s"


def call(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(A + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            raw, code = resp.read(), resp.status
    except urllib.error.HTTPError as err:
        raw, code = err.read(), err.code
    try:
        parsed = json.loads(raw) if raw else None
    except ValueError:
        parsed = raw.decode(errors="replace")
    return code, parsed


def reset():
    code, body = call("POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False})
    print(f"{ts()} reset → {code}")
    if code != 200:
        sys.exit(f"сброс: {code} {body}")


def servers():
    code, page = call("GET", "/units?implements=vms.server/1&limit=100")
    if code != 200:
        return f"GET /units {code}"
    return [(u["name"], u["properties"].get("allocated"), u["version"]) for u in page["items"]]


def domain_id():
    code, page = call("GET", "/units?kind=domain&limit=10")
    return page["items"][0]["uid"]


def node3():
    code, unit = call("GET", f"/units/{NODE3}")
    if code != 200:
        return f"GET Node3 {code} {unit.get('code') if isinstance(unit, dict) else unit}"
    return f"allocated={unit['properties'].get('allocated')} version={unit['version']}"


def call_move(d1):
    data = json.dumps({"parentId": d1}).encode()
    req = urllib.request.Request(f"{A}/units/{NODE3}/move", data=data, method="POST")
    req.add_header("Content-Type", "application/json")
    req.add_header("If-Match", f'"{FIXTURE_VERSION}"')
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            return resp.status, json.loads(resp.read())
    except urllib.error.HTTPError as err:
        return err.code, json.loads(err.read() or b"null")


def repeat_body(d1):
    return {
        "idempotencyKey": str(uuid.uuid4()),
        "items": [{"uid": NODE3, "move": d1, "params": {}}],
        "expectedVersions": {NODE3: FIXTURE_VERSION},
    }


def run_repeat(label, d1):
    body = repeat_body(d1)
    a = call("POST", "/operations", body)
    b = call("POST", "/operations", body)
    print(f"{ts()} {label}: первый POST /operations → {a[0]}, второй → {b[0]}, ответы равны: {a == b}")
    for name, (code, resp) in (("первый", a), ("второй", b)):
        if code >= 400:
            print(f"    {name}: {json.dumps(resp, ensure_ascii=False)}")
    if a[0] < 300:
        op = a[1]["id"]
        for _ in range(100):
            code, cur = call("GET", f"/operations/{op}")
            if cur.get("state") in ("done", "failed", "cancelled"):
                break
            time.sleep(0.2)
        print(f"    итог операции: state={cur.get('state')} items={json.dumps(cur['items'], ensure_ascii=False)}")
    return a


def wait_unallocated(limit=180):
    deadline = time.monotonic() + limit
    while time.monotonic() < deadline:
        if node3().startswith("allocated=False"):
            return True
        time.sleep(1)
    return False


def main():
    d1 = domain_id()
    print(f"{ts()} домен {d1}; версия Node3 в наборе {FIXTURE_VERSION}")

    print("== 1. Эталон: сброс, затем тело теста 77")
    reset()
    if not wait_unallocated():
        sys.exit("Node3 не стал нераспределённым за 180 с")
    print(f"{ts()} Node3: {node3()}")
    run_repeat("эталон", d1)
    print(f"{ts()} Node3 после операции: {node3()}")

    print("== 2. Приём Node3 (тест 75), сброс, сразу тело теста 77 (как тесты 75 → 77)")
    reset()
    wait_unallocated()
    code, resp = call_move(d1)
    print(f"{ts()} POST /units/Node3/move в домен → {code} allocated={resp.get('properties', {}).get('allocated') if isinstance(resp, dict) else resp}")
    reset()
    run_repeat("сразу после сброса", d1)
    print(f"{ts()} серверы A: {servers()}")
    print(f"{ts()} Node3: {node3()}")

    print("== 3. Опрос Node3 после сброса")
    for _ in range(40):
        print(f"{ts()} Node3: {node3()}")
        if node3().startswith("allocated=False"):
            break
        time.sleep(0.5)
    print(f"{ts()} серверы A: {servers()}")

    rounds = int(sys.argv[1]) if len(sys.argv) > 1 else 0
    for n in range(1, rounds + 1):
        print(f"== 4.{n}. Приём Node3, сброс, опрос списка серверов A каждые 0,1 с в течение 5 с")
        wait_unallocated()
        code, resp = call_move(d1)
        print(f"{ts()} move → {code}")
        reset()
        seen = []
        end = time.monotonic() + 5
        while time.monotonic() < end:
            names = servers()
            state = [x for x in names if x[0] == "Node3"] if isinstance(names, list) else names
            if not seen or seen[-1][1] != state:
                seen.append((ts(), state))
            time.sleep(0.1)
        for at, state in seen:
            print(f"{at} Node3 в списке A: {state or 'НЕТ'}")

    print("== Уборка")
    reset()
    print(f"{ts()} Node3 нераспределённый: {wait_unallocated()}; {node3()}")


if __name__ == "__main__":
    main()
