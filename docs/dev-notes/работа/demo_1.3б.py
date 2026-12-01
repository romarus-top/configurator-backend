#!/usr/bin/env python3
"""Показ этапа 1.3б через HTTP на поддельном NGP (tests/demo/1.3б.md, раздел 3).

Нужен стенд make run2: экземпляры А (18081), Б (18082), управление подделки 21110.
Шаги — план 1.3б, раздел 2.1: перенос папки с подпапками и откат, отказы переноса,
writeStopped тома и откат, freeBytes диска сервера до и после хранилища с томом, GET /me на А и Б.
Пароли и токены не печатает.
"""
import json
import time
import urllib.error
import urllib.request
import uuid

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"
CONTROL = "http://127.0.0.1:21110"

# Набор one-domain (tests/fakengp/data/one-domain.json), те же uid, что в tests/scenarios/new_caps_test.go.
ROOT = "40000001-0000-4000-8000-000000000000"      # «Офис на Тверской»
MAIN = "40000002-0000-4000-8000-000000000000"      # «Главное здание»
SUBS = ["40000003-0000-4000-8000-000000000000", "40000004-0000-4000-8000-000000000000",
        "40000005-0000-4000-8000-000000000000"]    # его подпапки
ENTRANCE = SUBS[0]
SHOP = "40000006-0000-4000-8000-000000000000"      # «Цех»
GATE = "40000007-0000-4000-8000-000000000000"      # «КПП»
CAMERA = "30000013-0000-4000-8000-000000000000"    # «Главный вход», член «Входной группы»
VOLUME = "60000001-0000-4000-8000-000000000000"    # том-каталог D: сервера «Офис»
SERVER = "20000001-0000-4000-8000-000000000000"    # «Офис»
PARTITION_SERVER = "20000005-0000-4000-8000-000000000000"  # «КПП»: том на разделе D:
OTHER_NODE = "20000004-0000-4000-8000-000000000000"
GIB, TIB = 1 << 30, 1 << 40


def call(base, method, path, body=None, headers=None, timeout=60):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    started = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw, code = resp.read(), resp.status
    except urllib.error.HTTPError as e:
        raw, code = e.read(), e.code
    ms = (time.monotonic() - started) * 1000
    try:
        out = json.loads(raw) if raw else None
    except ValueError:
        out = raw.decode(errors="replace")
    return code, out, ms


def unit(base, uid):
    code, out, _ = call(base, "GET", "/units/" + uid)
    assert code == 200, (code, out)
    return out


def name(base, uid):
    return unit(base, uid).get("name") if uid else "корень домена"


def wait(what, check, deadline=7.0):
    started = time.monotonic()
    while time.monotonic() - started < deadline:
        if check():
            return time.monotonic() - started
        time.sleep(0.05)
    raise SystemExit(f"не дождались: {what}")


def run_op(base, items, expected):
    """Как WebUI opRun (../consolem/index.html:5541): POST /operations с wait, затем опрос до done."""
    body = {"idempotencyKey": "demo-1.3b-" + uuid.uuid4().hex[:12], "items": items,
            "expectedVersions": expected, "wait": True}
    code, op, ms = call(base, "POST", "/operations", body)
    assert code in (200, 202), (code, op)
    while op["state"] != "done":
        time.sleep(0.1)
        _, op, _ = call(base, "GET", "/operations/" + op["id"])
    return code, op, ms


def disk(base, server, letter):
    for d in unit(base, server)["status"]["observed"]["disks"]:
        if d["disk"] == letter:
            return d.get("freeBytes"), d["sizeBytes"]
    raise SystemExit(f"у сервера {server} нет диска {letter}")


def gib(n):
    return f"{n / GIB:,.2f} ГиБ".replace(",", " ")


def folders():
    print("\n== 1. Перенос папки с подпапками ==")
    main = unit(A, MAIN)
    cam = unit(A, CAMERA)["folders"]
    print(f"«{main['name']}» под «{name(A, main['parentId'])}», подпапки "
          f"{[name(A, s) for s in SUBS]}; камера «{name(A, CAMERA)}» — член {len(cam)} папок, "
          f"среди них «{name(A, ENTRANCE)}»: {ENTRANCE in cam}")

    code, out, _ = call(A, "POST", f"/units/{MAIN}/move", {"parentId": SHOP})
    print(f"POST /units/{{«Главное здание»}}/move без If-Match → {code} {out['code']}")
    code, out, _ = call(A, "POST", f"/units/{MAIN}/move", {"parentId": ENTRANCE},
                        {"If-Match": f'"{main["version"]}"'})
    print(f"перенос под свою подпапку «{name(A, ENTRANCE)}» → {code} {out['code']} field={out.get('field')}")

    code, moved, ms = call(A, "POST", f"/units/{MAIN}/move", {"parentId": SHOP},
                           {"If-Match": f'"{main["version"]}"'})
    print(f"POST /units/{{«Главное здание»}}/move на А в «Цех» → {code} за {ms:.0f} мс; "
          f"parentId={name(A, moved['parentId'])}")
    t = wait("Б видит перенос", lambda: unit(B, MAIN)["parentId"] == SHOP)
    print(f"на Б: «Главное здание» под «Цех» через {t:.2f} с; подпапки под "
          f"{sorted({name(B, unit(B, s)['parentId']) for s in SUBS})}; папки камеры не изменились: "
          f"{unit(B, CAMERA)['folders'] == cam}")

    # Перенос в корень и обратно — путём WebUI (POST /operations, шаг move, ../consolem/index.html:18569).
    shop = unit(B, SHOP)
    code, op, ms = run_op(B, [{"uid": SHOP, "move": None}], {SHOP: shop["version"]})
    t = wait("А видит «Цех» в корне", lambda: unit(A, SHOP)["parentId"] is None)
    print(f"POST /operations на Б: «Цех» в корень домена → {code} за {ms:.0f} мс; "
          f"шаг {op['items'][0]['state']}; на А parentId=null через {t:.2f} с")
    shop = unit(B, SHOP)
    code, op, _ = run_op(B, [{"uid": SHOP, "move": ROOT}], {SHOP: shop["version"]})
    print(f"«Цех» обратно под «{name(B, ROOT)}» → шаг {op['items'][0]['state']}")

    print("\n== 2. «Отменить» перенос ==")
    main = unit(A, MAIN)
    code, op, _ = run_op(A, [{"uid": MAIN, "move": GATE}], {MAIN: main["version"]})
    print(f"перенос «Главного здания» из «Цеха» в «КПП» на А: операция {op['id'][:8]}… "
          f"state={op['state']} шаг={op['items'][0]['state']}")
    # Откат на Б сразу, без ожидания, пока Б увидит перенос: шаг сверяет родителя по группам NGP (А6-4).
    code, rev, _ = call(B, "POST", f"/operations/{op['id']}/revert")
    print(f"POST /operations/{{id}}/revert на Б → {code}")
    while rev["state"] != "done":
        time.sleep(0.1)
        _, rev, _ = call(B, "GET", "/operations/" + rev["id"])
    t = wait("откат виден на А", lambda: unit(A, MAIN)["parentId"] == SHOP)
    print(f"откат {rev['id'][:8]}… revertOf={str(rev.get('revertOf'))[:8]}…: шаг {rev['items'][0]['state']}; "
          f"на А «Главное здание» снова под «{name(A, SHOP)}» через {t:.2f} с; подпапки под "
          f"{sorted({name(A, unit(A, s)['parentId']) for s in SUBS})}")


def volume():
    print("\n== 3. Том: writeStopped ==")
    v = unit(A, VOLUME)
    p = v["properties"]
    print(f"том «{v['name']}»: writeStopped={p.get('writeStopped')} state={p.get('state')}")
    code, out, ms = call(A, "PATCH", "/units/" + VOLUME, {"properties": {"writeStopped": True}},
                         {"If-Match": f'"{v["version"]}"'})
    p = out["properties"]
    print(f"PATCH writeStopped=true на А → {code} за {ms:.0f} мс; writeStopped={p['writeStopped']} "
          f"state={p['state']}")
    t = wait("Б видит writeStopped", lambda: unit(B, VOLUME)["properties"].get("writeStopped") is True)
    print(f"на Б writeStopped=true через {t:.2f} с, state={unit(B, VOLUME)['properties']['state']}")
    v = unit(B, VOLUME)
    code, op, _ = run_op(B, [{"uid": VOLUME, "patch": {"properties": {"writeStopped": False}}}],
                         {VOLUME: v["version"]})
    print(f"снятие на Б (POST /operations, шаг patch) → шаг {op['items'][0]['state']}")
    t = wait("А видит снятие", lambda: unit(A, VOLUME)["properties"].get("writeStopped") is False)
    print(f"на А writeStopped=false через {t:.2f} с, state={unit(A, VOLUME)['properties']['state']}")


def free_bytes():
    print("\n== 4. freeBytes диска сервера ==")
    physical = 5 * TIB
    code, _, _ = call(CONTROL, "POST", "/control/disks",
                      {"node": SERVER, "path": "F:\\", "capacity": 8 * TIB, "free": physical})
    print(f"подделка: диск F: сервера «Офис» 8 ТиБ, физически свободно {gib(physical)} → {code}")
    t = wait("кэш GetSpace обновился", lambda: disk(A, SERVER, "F:")[0] == physical)
    free, size = disk(A, SERVER, "F:")
    print(f"GET сервера на А: F: sizeBytes={gib(size)} freeBytes={gib(free)} (кэш GetSpace обновился за {t:.1f} с)")

    quota = 100 * GIB
    row = {"kind": "archive.local", "parentId": SERVER, "name": "Хранилище показа 1.3б",
           "properties": {"storage": "object", "encrypted": False, "retentionDays": 14, "provider": None},
           "children": [{"kind": "volume", "name": "F:\\demo13b",
                         "properties": {"disk": "F:", "dir": "F:\\demo13b", "sizeBytes": quota, "mode": "dir"}}]}
    code, out, ms = call(A, "POST", "/units", {"idempotencyKey": "demo-1.3b-" + uuid.uuid4().hex[:12], "items": [row]})
    assert code == 200 and len(out.get("done") or []) == 1, (code, out)
    units = out["done"][0]["units"]
    print(f"POST /units: хранилище с томом 100 ГиБ → {code} за {ms:.0f} мс, объектов {len(units)}")
    free_a, _ = disk(A, SERVER, "F:")
    sp = lambda n: f"{n:,}".replace(",", " ")
    print(f"на А: freeBytes={gib(free_a)}, меньше на {sp(physical - free_a)} байт "
          f"(квота {sp(quota)} + метаданные тома 20 480)")
    t = wait("Б увидел уменьшение", lambda: disk(B, SERVER, "F:")[0] == free_a)
    print(f"на Б то же значение через {t:.1f} с")

    storage = unit(A, units[0]["uid"])
    code, _, _ = call(A, "DELETE", "/units/" + storage["uid"], headers={"If-Match": f'"{storage["version"]}"'})
    free_a, _ = disk(A, SERVER, "F:")
    print(f"DELETE хранилища → {code}; freeBytes на А={gib(free_a)} (вернулось: {free_a == physical})")
    free, size = disk(A, PARTITION_SERVER, "D:")
    print(f"сервер «КПП», D: — том на разделе целиком: freeBytes={free}, sizeBytes={gib(size)}")


def me():
    print("\n== 5. GET /me: serverId ==")
    for base, label in ((A, "А"), (B, "Б")):
        _, out, ms = call(base, "GET", "/me")
        print(f"GET /me на {label} → serverId={out.get('serverId')} («{name(base, out.get('serverId'))}») за {ms:.0f} мс")
    print("разные узлы у А и Б показывает сценарий TestA6MeServerID (раздел 4.1): make run2 подключает оба к одному узлу")


def main():
    code, _, ms = call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False}, timeout=180)
    print(f"POST /test/reset на А → {code} за {ms / 1000:.1f} с")
    folders()
    volume()
    free_bytes()
    me()


if __name__ == "__main__":
    main()
