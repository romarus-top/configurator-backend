#!/usr/bin/env python3
"""Показ этапа 1.3б через HTTP на стенде NGP (tests/demo/1.3б.md, раздел 3).

Нужен стенд make stand: экземпляры А (18081), Б (18082).
Шаги — план 1.3б, раздел 2.1: перенос папки с подпапками и откат, отказы переноса,
writeStopped тома и откат, freeBytes диска сервера, GET /me на А и Б.
Пароли и токены не печатает.
"""
import json
import time
import urllib.error
import urllib.request
import uuid

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"

# Стенд (tests/stand/desired.json).
DOMAIN = "a5a2262b-e5d0-57de-800d-78e22220b623"
ROOT = "363e21d7-7413-41ab-b50f-d5ac7798187e"      # «Папка A»
SHOP = "b19df4d8-1f16-46f9-aa20-e4eb230ed690"      # «Папка B»
GATE = "8a40c41e-7ac3-4928-a226-3639de5da532"      # «Папка C»
CAMERA = "2ef43646-90fc-5042-afb9-018acc0d6b54"    # «Главный вход»
VOLUME = "b6a31129-e27c-5128-8c86-a75198434c14"    # том Archive на Node1
SERVER = "140d9fa4-b741-5ab1-8cde-c8c5438b74fb"    # «Node1»
GIB = 1 << 30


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
    body = {"idempotencyKey": "demo-1.3b-" + uuid.uuid4().hex[:12], "items": items,
            "expectedVersions": expected, "wait": True}
    code, op, ms = call(base, "POST", "/operations", body)
    assert code in (200, 202), (code, op)
    while op["state"] != "done":
        time.sleep(0.1)
        _, op, _ = call(base, "GET", "/operations/" + op["id"])
    return code, op, ms


def gib(n):
    return f"{n / GIB:,.2f} ГиБ".replace(",", " ")


def folders():
    print("\n== 1. Перенос папки с подпапками ==")
    # Создаём временную папку и подпапку под «Папка A» для демонстрации переноса.
    c1, r1, _ = call(A, "POST", "/units", {
        "idempotencyKey": "demo-1.3b-" + uuid.uuid4().hex[:12],
        "items": [{"kind": "folder", "name": "Показ-здание", "domainId": DOMAIN, "parentId": ROOT}],
    })
    assert c1 == 200, (c1, r1)
    main_uid = r1["done"][0]["units"][0]["uid"]
    c2, r2, _ = call(A, "POST", "/units", {
        "idempotencyKey": "demo-1.3b-" + uuid.uuid4().hex[:12],
        "items": [{"kind": "folder", "name": "Показ-подпапка", "domainId": DOMAIN, "parentId": main_uid}],
    })
    assert c2 == 200, (c2, r2)
    sub_uid = r2["done"][0]["units"][0]["uid"]

    wait("Б видит новую папку", lambda: call(B, "GET", "/units/" + sub_uid)[0] == 200)
    main = unit(A, main_uid)
    cam = unit(A, CAMERA)["folders"]
    print(f"«{main['name']}» под «{name(A, main['parentId'])}», подпапка «{name(A, sub_uid)}»; "
          f"камера «{name(A, CAMERA)}» — член {len(cam)} папок")

    code, out, _ = call(A, "POST", f"/units/{main_uid}/move", {"parentId": SHOP})
    print(f"POST /units/{{«Показ-здание»}}/move без If-Match → {code} {out['code']}")
    code, out, _ = call(A, "POST", f"/units/{main_uid}/move", {"parentId": sub_uid},
                        {"If-Match": f'"{main["version"]}"'})
    print(f"перенос под свою подпапку «{name(A, sub_uid)}» → {code} {out['code']} field={out.get('field')}")

    code, moved, ms = call(A, "POST", f"/units/{main_uid}/move", {"parentId": SHOP},
                           {"If-Match": f'"{main["version"]}"'})
    print(f"POST /units/{{«Показ-здание»}}/move на А в «{name(A, SHOP)}» → {code} за {ms:.0f} мс; "
          f"parentId={name(A, moved['parentId'])}")
    t = wait("Б видит перенос", lambda: unit(B, main_uid)["parentId"] == SHOP)
    print(f"на Б: «Показ-здание» под «{name(B, SHOP)}» через {t:.2f} с; подпапка под "
          f"«{name(B, unit(B, sub_uid)['parentId'])}»; папки камеры не изменились: "
          f"{unit(B, CAMERA)['folders'] == cam}")

    shop = unit(B, SHOP)
    code, op, ms = run_op(B, [{"uid": SHOP, "move": None}], {SHOP: shop["version"]})
    t = wait("А видит «Папка B» в корне", lambda: unit(A, SHOP)["parentId"] is None)
    print(f"POST /operations на Б: «Папка B» в корень домена → {code} за {ms:.0f} мс; "
          f"шаг {op['items'][0]['state']}; на А parentId=null через {t:.2f} с")

    print("\n== 2. «Отменить» перенос ==")
    main = unit(A, main_uid)
    code, op, _ = run_op(A, [{"uid": main_uid, "move": GATE}], {main_uid: main["version"]})
    print(f"перенос «Показ-здание» из «Папка B» в «Папка C» на А: операция {op['id'][:8]}… "
          f"state={op['state']} шаг={op['items'][0]['state']}")
    code, rev, _ = call(B, "POST", f"/operations/{op['id']}/revert")
    print(f"POST /operations/{{id}}/revert на Б → {code}")
    while rev["state"] != "done":
        time.sleep(0.1)
        _, rev, _ = call(B, "GET", "/operations/" + rev["id"])
    t = wait("откат виден на А", lambda: unit(A, main_uid)["parentId"] == SHOP)
    print(f"откат {rev['id'][:8]}… revertOf={str(rev.get('revertOf'))[:8]}…: шаг {rev['items'][0]['state']}; "
          f"на А «Показ-здание» снова под «{name(A, SHOP)}» через {t:.2f} с")


def volume():
    print("\n== 3. Том: writeStopped ==")
    v = unit(A, VOLUME)
    p = v["properties"]
    print(f"том «{v['name']}»: writeStopped={p.get('writeStopped')} state={p.get('state')}")
    code, out, ms = call(A, "PATCH", "/units/" + VOLUME, {"properties": {"writeStopped": True}},
                         {"If-Match": f'"{v["version"]}"'})
    p = out["properties"]
    print(f"PATCH writeStopped=true на А → {code} за {ms:.0f} мс; writeStopped={p.get('writeStopped')} "
          f"state={p.get('state')}")
    t = wait("Б видит writeStopped", lambda: unit(B, VOLUME)["properties"].get("writeStopped") is True)
    print(f"на Б writeStopped=true через {t:.2f} с, state={unit(B, VOLUME)['properties'].get('state')}")
    v = unit(B, VOLUME)
    code, op, _ = run_op(B, [{"uid": VOLUME, "patch": {"properties": {"writeStopped": False}}}],
                         {VOLUME: v["version"]})
    print(f"снятие на Б (POST /operations, шаг patch) → шаг {op['items'][0]['state']}")
    t = wait("А видит снятие", lambda: unit(A, VOLUME)["properties"].get("writeStopped") is False)
    print(f"на А writeStopped=false через {t:.2f} с, state={unit(A, VOLUME)['properties'].get('state')}")


def free_bytes():
    print("\n== 4. freeBytes диска сервера ==")
    disks = unit(A, SERVER)["status"]["observed"].get("disks", [])
    for d in disks:
        fb = gib(d["freeBytes"]) if d.get("freeBytes") is not None else "None"
        sb = gib(d["sizeBytes"]) if d.get("sizeBytes") is not None else "None"
        print(f"диск {d.get('disk')}: sizeBytes={sb} freeBytes={fb}")


def me():
    print("\n== 5. GET /me: serverId ==")
    for base, label in ((A, "А"), (B, "Б")):
        _, out, ms = call(base, "GET", "/me")
        print(f"GET /me на {label} → serverId={out.get('serverId')} («{name(base, out.get('serverId'))}») за {ms:.0f} мс")


def main():
    code, _, ms = call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False}, timeout=180)
    print(f"POST /test/reset на А → {code} за {ms / 1000:.1f} с")
    folders()
    volume()
    free_bytes()
    me()
    call(A, "POST", "/test/reset", {"fixture": "one-domain", "freezeClock": False}, timeout=180)


if __name__ == "__main__":
    main()
