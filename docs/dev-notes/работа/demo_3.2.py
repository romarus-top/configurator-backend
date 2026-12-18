#!/usr/bin/env python3
"""Показ этапа 3.2 через HTTP на стенде NGP (tests/demo/3.2.md, раздел 3).

Нужен стенд make stand: экземпляры А (18081), Б (18082).
Шаги — план 3.2, раздел 2.1: чтение прав, применение черновика, отказы пакета, права папки,
управляющий (actAs u1), политика паролей. Паролей и токенов не печатает.
"""
import copy
import json
import sys
import time
import urllib.error
import urllib.request

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"

ENTRANCE = "363e21d7-7413-41ab-b50f-d5ac7798187e"    # «Папка A»
NEW_ID = "9fff0032-0000-4000-8000-000000000001"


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


def access(base=A):
    return ok(call(base, "GET", "/access"), 200)


def role(view, rid):
    return next(r for r in view["roles"] if r["id"] == rid)


def find_role(view, *names):
    for n in names:
        for r in view["roles"]:
            if r["name"].lower() == n.lower():
                return r["id"]
    return view["roles"][0]["id"]


def users(base=A, q=""):
    return ok(call(base, "GET", "/access/users?limit=500" + ("&q=" + q if q else "")), 200)["items"]


def user_by_login(base, login):
    return next(u for u in users(base, login) if u["login"] == login)


def role_set(view, rid, **fields):
    row = copy.deepcopy(role(view, rid))
    row.update(fields)
    return {"kind": "role", "id": rid, "op": "set", "value": row}


def user_set(row):
    return {"kind": "user", "id": row["id"], "op": "set", "value": row}


def apply(base, version, *changes, text="Показ 3.2", dry=False):
    body = {"version": version, "changes": list(changes), "history": [{"text": text}], "cellHistory": []}
    if dry:
        body["dryRun"] = True
    return call(base, "POST", "/access/apply", body)


def problem(out):
    return f"{out.get('code')}" + (f" field={out['field']}" if out.get("field") else "")


def read():
    print("\n== 1. Чтение модели прав ==")
    print("сброс →", reset())
    code, view, ms = call(A, "GET", "/access")
    print(f"GET /access на А → {code} за {ms:.0f} мс: ролей {len(view['roles'])}, версия {view['version']}")
    for r in view["roles"]:
        g = r["global"]
        print(f"  {r['name']}: unr={g.get('unr')}, функций {len(g.get('feat') or [])}, папок {len(r.get('folderAccess') or {})}, объектов {r.get('objectAccessCount')}")
    code, page, ms = call(A, "GET", "/access/users?limit=100")
    print(f"GET /access/users?limit=100 → {code} за {ms:.0f} мс: строк {len(page['items'])}")
    op_id = find_role(view, "operator", "Оператор")
    code, page, ms = call(A, "GET", f"/access/roles/{op_id}/objects")
    print(f"GET /access/roles/{op_id[:8]}…/objects → {code} за {ms:.0f} мс, объектов {len(page['items'])}")
    code, page, _ = call(A, "GET", "/access/history?limit=5")
    print(f"GET /access/history → {code}, записей {len(page['items'])}")


def apply_draft():
    print("\n== 2. Применить черновик ==")
    v0 = access()
    op_id = find_role(v0, "operator", "Оператор")
    new = {"id": NEW_ID, "login": "demo.user", "name": "Пользователь показа", "email": "", "enabled": True,
           "roleIds": [op_id], "roleUntil": {}, "lastLoginDate": None, "expiresDate": None,
           "webSessions": 0, "mobileSessions": 0, "catalogId": None, "password": "Zyxwvu98"}
    changes = [role_set(v0, op_id, comment="Показ 3.2"), user_set(new)]
    code, out, ms = apply(A, v0["version"], *changes, dry=True)
    print(f"dryRun на А → {code} за {ms:.0f} мс: applied={out['applied']}, access={out['access']}")
    code, out, ms = apply(A, v0["version"], *changes, text="Показ 3.2: роль и пользователь demo.user")
    print(f"POST /access/apply на А → {code} за {ms:.0f} мс: applied={out['applied']}, версия {v0['version']} → {out['access']['version']}")
    v1 = out["access"]["version"]
    t = wait("версия на Б", lambda: access(B)["version"] == v1)
    vb = access(B)
    nu = next(u for u in users(B, "demo.user") if u["id"] == NEW_ID)
    print(f"на Б через {t:.2f} с: роль «{role(vb, op_id)['name']}», пользователь {nu['login']} hasPassword={nu['hasPassword']}")
    print(f"пароля в ответах нет: {'Zyxwvu98' not in json.dumps([vb, users(B)])}")


def refusals():
    print("\n== 3. Отказы пакета ==")
    v0 = access()
    ver = v0["version"]
    me = user_by_login(A, "root")
    admin_id = find_role(v0, "admin", "Администратор")
    op_id = find_role(v0, "operator", "Оператор")
    u1 = user_by_login(A, "u1")
    dup = {**copy.deepcopy(u1), "login": me["login"].upper()}
    code, out, _ = apply(A, ver, user_set(dup))
    print(f"логин «{dup['login']}» уже занят (без учёта регистра) → {code} {problem(out)}")
    self_off = {**copy.deepcopy(me), "roleIds": [r for r in me["roleIds"] if r != admin_id]}
    code, out, _ = apply(A, ver, user_set(self_off))
    print(f"снять с себя «Администратора» → {code} {problem(out)}")
    code, out, _ = apply(A, ver, role_set(v0, op_id, comment="первая"))
    v1 = out["access"]["version"]
    code, out, _ = apply(A, ver, role_set(v0, op_id, comment="по старой версии"))
    print(f"пакет по версии {ver} после записи {v1} → {code} {problem(out)}, current={out['current']['version']}")


def folders():
    print("\n== 4. Права папки и камера в папке ==")
    v0 = access()
    op_id = find_role(v0, "operator", "Оператор")
    fa = dict(role(v0, op_id).get("folderAccess") or {})
    fa[ENTRANCE] = {"cam": "ARCHIVE"}
    code, out, ms = apply(A, v0["version"], role_set(v0, op_id, folderAccess=fa), text="Показ 3.2: папка A cam=ARCHIVE")
    print(f"роль «{role(v0, op_id)['name']}»: папка «Папка A» cam=ARCHIVE → {code} за {ms:.0f} мс")
    v1 = access(B)
    print(f"на Б права папки: {role(v1, op_id)['folderAccess'].get(ENTRANCE)}, объектов {role(v1, op_id)['objectAccessCount']}")


def policy():
    print("\n== 5. Политика паролей ==")
    code, p, _ = call(A, "GET", "/access/policy")
    print(f"GET /access/policy → {code}: pwdMinLength={p['pwdMinLength']}, pwdComplexity={p['pwdComplexity']}")
    code, out, ms = call(A, "PATCH", "/access/policy", {"pwdMinLength": 10}, {"If-Match": f'"{p["version"]}"'})
    print(f"PATCH pwdMinLength=10 → {code} за {ms:.0f} мс, на Б pwdMinLength={ok(call(B, 'GET', '/access/policy'), 200)['pwdMinLength']}")
    v0 = access()
    u1 = user_by_login(A, "u1")
    row = {**copy.deepcopy(u1), "password": "Zyxwvu98"}
    code, out, _ = apply(A, v0["version"], user_set(row))
    print(f"пароль 8 знаков → {code} {problem(out)}")
    # Восстанавливаем политику
    p2 = ok(call(A, "GET", "/access/policy"), 200)
    call(A, "PATCH", "/access/policy", {"pwdMinLength": p["pwdMinLength"]}, {"If-Match": f'"{p2["version"]}"'})


STEPS = {"read": read, "apply": apply_draft, "refusals": refusals, "folders": folders, "policy": policy}

if __name__ == "__main__":
    names = sys.argv[1:] or list(STEPS)
    if names == ["webui"]:
        print("сброс →", reset())
        raise SystemExit
    for n in names:
        STEPS[n]()
    print("\nсброс в конце →", reset())
