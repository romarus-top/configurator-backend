#!/usr/bin/env python3
"""Показ этапа 3.2 через HTTP на поддельном NGP (tests/demo/3.2.md, раздел 3).

Нужен стенд make run2: экземпляры А (18081), Б (18082), управление подделки 21110.
Шаги — план 3.2, раздел 2.1: чтение прав, применение черновика, отказы пакета, права папки,
управляющий (actAs), правка мимо бакенда, политика и снятие блокировки. Паролей и токенов не печатает:
пароли пакета — тестовые значения подделки, в вывод не попадают.
"""
import copy
import json
import sys
import time
import urllib.error
import urllib.request

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"
CONTROL = "http://127.0.0.1:21110"

# Набор one-domain (tests/fakengp/data/one-domain.json).
ME = "90000001-0000-4000-8000-000000000000"          # root
ADMIN = "80000001-0000-4000-8000-000000000000"       # «Администратор»
OPERATOR = "80000003-0000-4000-8000-000000000000"    # «Оператор»: папки и объекты
CHIEF = "80000005-0000-4000-8000-000000000000"       # «Старший охраны»: USERS_RIGHTS_SETUP, ur=ALL
AUDITOR = "80000007-0000-4000-8000-000000000000"     # «Аудитор»: без папок и объектов
GUARD5 = "90000018-0000-4000-8000-000000000000"      # заблокирован до срока в наборе
ENTRANCE = "40000003-0000-4000-8000-000000000000"    # папка «Входная группа»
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


def reset(act_as=None):
    body = {"fixture": "one-domain", "freezeClock": False}
    if act_as:
        body["actAs"] = act_as
    code, out, ms = call(A, "POST", "/test/reset", body)
    assert code == 200, (code, out)
    return f"{code} за {ms / 1000:.1f} с"


def access(base=A):
    return ok(call(base, "GET", "/access"), 200)


def role(view, rid):
    return next(r for r in view["roles"] if r["id"] == rid)


def users(base=A, q=""):
    return ok(call(base, "GET", "/access/users?limit=500" + ("&q=" + q if q else "")), 200)["items"]


def user(base, uid):
    return next(u for u in users(base) if u["id"] == uid)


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
    print("сброс one-domain →", reset())
    code, view, ms = call(A, "GET", "/access")
    print(f"GET /access на А → {code} за {ms:.0f} мс: ролей {len(view['roles'])}, версия {view['version']}")
    for r in view["roles"]:
        g = r["global"]
        print(f"  {r['name']}: unr={g.get('unr')}, функций {len(g.get('feat') or [])}, папок {len(r.get('folderAccess') or {})}, объектов {r.get('objectAccessCount')}")
    code, page, ms = call(A, "GET", "/access/users?limit=100")
    print(f"GET /access/users?limit=100 → {code} за {ms:.0f} мс: строк {len(page['items'])}, дальше курсор: {bool(page.get('nextCursor'))}")
    print(f"всего пользователей (страницами по 500): {len(users())}")
    code, page, _ = call(A, "GET", "/access/groups")
    print(f"GET /access/groups → {code}, групп {len(page['items'])} (П-32-2)")
    code, page, ms = call(A, "GET", f"/access/roles/{OPERATOR}/objects")
    print(f"GET /access/roles/<Оператор>/objects → {code} за {ms:.0f} мс, объектов {len(page['items'])}")
    code, page, _ = call(A, "GET", "/access/history?limit=5")
    print(f"GET /access/history → {code}, первые записи: {[h['text'] for h in page['items'][:2]]}")


def apply_draft():
    print("\n== 2. Применить черновик ==")
    reset()
    v0 = access()
    new = {"id": NEW_ID, "login": "demo.user", "name": "Пользователь показа", "email": "", "enabled": True,
           "roleIds": [AUDITOR], "roleUntil": {}, "lastLoginDate": None, "expiresDate": None,
           "webSessions": 0, "mobileSessions": 0, "catalogId": None, "password": "Zyxwvu98"}
    changes = [role_set(v0, AUDITOR, name="Аудитор (показ)"), user_set(new)]
    code, out, ms = apply(A, v0["version"], *changes, dry=True)
    print(f"dryRun на А → {code} за {ms:.0f} мс: applied={out['applied']}, access={out['access']}")
    code, out, ms = apply(A, v0["version"], *changes, text="Показ 3.2: роль и пользователь demo.user")
    print(f"POST /access/apply на А → {code} за {ms:.0f} мс: applied={out['applied']}, версия {v0['version']} → {out['access']['version']}")
    v1 = out["access"]["version"]
    t = wait("версия на Б", lambda: access(B)["version"] == v1)
    vb = access(B)
    nu = next(u for u in users(B, "demo.user") if u["id"] == NEW_ID)
    print(f"на Б через {t:.2f} с: роль «{role(vb, AUDITOR)['name']}», пользователь {nu['login']} роли {nu['roleIds'] == [AUDITOR]}, hasPassword={nu['hasPassword']}, passwordByAdmin={nu['passwordByAdmin']}")
    h = ok(call(B, "GET", "/access/history?limit=1"), 200)["items"][0]
    print(f"история на Б: «{h['text']}», автор {h['actor']}")
    print(f"пароля в ответах нет: {'Zyxwvu98' not in json.dumps([vb, users(B), h])}")


def refusals():
    print("\n== 3. Отказы пакета ==")
    reset()
    v0 = access()
    ver = v0["version"]
    me = user(A, ME)
    dup = {**copy.deepcopy(user(A, "90000025-0000-4000-8000-000000000000")), "login": me["login"].upper()}
    code, out, _ = apply(A, ver, user_set(dup))
    print(f"логин «{dup['login']}» уже занят (без учёта регистра) → {code} {problem(out)}")
    self_off = {**copy.deepcopy(me), "roleIds": [r for r in me["roleIds"] if r != ADMIN]}
    code, out, _ = apply(A, ver, user_set(self_off))
    print(f"снять с себя «Администратора» → {code} {problem(out)}")
    code, out, _ = apply(A, ver, role_set(v0, AUDITOR, comment="первая"))
    v1 = out["access"]["version"]
    code, out, _ = apply(A, ver, role_set(v0, AUDITOR, comment="по старой версии"))
    print(f"пакет по версии {ver} после записи {v1} → {code} {problem(out)}, current={out['current']['version']}")
    vb = access(B)
    print(f"на Б версия {vb['version']}, комментарий «{role(vb, AUDITOR)['comment']}», логин root на месте: {user(B, ME)['login'] == me['login']}")


def folders():
    print("\n== 4. Права папки и камера в папке ==")
    reset()
    v0 = access()
    fa = dict(role(v0, AUDITOR).get("folderAccess") or {})
    fa[ENTRANCE] = {"cam": "ARCHIVE"}
    code, out, ms = apply(A, v0["version"], role_set(v0, AUDITOR, folderAccess=fa), text="Показ 3.2: Аудитору — «Входная группа»")
    print(f"«Аудитор»: папка «Входная группа» cam=ARCHIVE → {code} за {ms:.0f} мс")
    v1 = access(B)
    print(f"на Б права папки «Аудитора»: {role(v1, AUDITOR)['folderAccess'].get(ENTRANCE)}, объектов {role(v1, AUDITOR)['objectAccessCount']}")
    cams = ok(call(A, "GET", "/units?kind=camera&limit=50"), 200)["items"]
    cam = next(c for c in cams if ENTRANCE not in ok(call(A, "GET", "/units/" + c["uid"]), 200).get("folders", []))
    unit = ok(call(A, "GET", "/units/" + cam["uid"]), 200)
    body = {"idempotencyKey": f"demo-3.2-folder-{int(time.time())}", "wait": True,
            "items": [{"uid": cam["uid"], "folders": unit["folders"] + [ENTRANCE]}],
            "expectedVersions": {cam["uid"]: unit["version"]}}
    code, out, ms = call(A, "POST", "/operations", body)
    print(f"камера «{unit['name']}» → «Входная группа»: POST /operations → {code} за {ms:.0f} мс")
    t = wait("камера в папке на Б", lambda: ENTRANCE in ok(call(B, "GET", "/units/" + cam["uid"]), 200).get("folders", []))
    v2 = access(B)
    print(f"на Б камера в папке через {t:.2f} с; версия прав {v1['version']} → {v2['version']} (членство папки не меняет права)")
    print(f"объектов «Аудитора» на Б: {role(v2, AUDITOR)['objectAccessCount']} — бакенд права папки на камеру не копирует; доступ даёт группа камер NGP")


def manager():
    print("\n== 5. Управляющий (actAs chief.guard) ==")
    print("сброс actAs chief.guard («Старший охраны»: USERS_RIGHTS_SETUP, ur=ALL) →", reset("chief.guard"))
    me = ok(call(A, "GET", "/me"), 200)
    print(f"GET /me → {me.get('login')}")
    v0 = access()
    root = user(A, ME)
    plain = copy.deepcopy(user(A, "90000025-0000-4000-8000-000000000000"))
    plain["name"] = "Заодно"
    cases = {
        "выключить администратора root": {**copy.deepcopy(root), "enabled": False},
        "назначить себе «Администратора»": None,
    }
    chief = next(u for u in users(A, "chief.guard") if u["login"] == "chief.guard")
    cases["назначить себе «Администратора»"] = {**copy.deepcopy(chief), "roleIds": chief["roleIds"] + [ADMIN]}
    for name, row in cases.items():
        code, out, _ = apply(A, v0["version"], user_set(plain), user_set(row))
        print(f"{name} + имя auditor → {code} {problem(out)}")
    print(f"имя auditor на Б: «{user(B, plain['id'])['name']}» — пакет не записан целиком")
    code, out, _ = apply(A, v0["version"], user_set(plain))
    print(f"только имя auditor → {code}, на Б «{user(B, plain['id'])['name']}»")
    print("сброс actAs guard1 («Охрана», без «Настройки прав») →", reset("guard1"))
    v0 = access()
    code, out, _ = apply(A, v0["version"], role_set(v0, AUDITOR, comment="охрана"))
    print(f"guard1: POST /access/apply → {code} {problem(out)}")
    code, out, _ = call(A, "PATCH", "/access/policy", {"pwdMinLength": 10}, {"If-Match": '"x"'})
    print(f"guard1: PATCH /access/policy → {code} {problem(out)}")


def bypass():
    print("\n== 6. Правка в NGP мимо бакенда ==")
    reset()
    v0 = access()
    code, _, _ = call(CONTROL, "POST", "/control/security", {"bypassEdit": {
        "modifiedRoles": [{"index": AUDITOR, "name": "Аудитор", "comment": "правка внешнего клиента"}]}})
    print(f"ручка подделки bypassEdit (комментарий «Аудитора») → {code}")
    code, out, _ = apply(A, v0["version"], role_set(v0, AUDITOR, comment="по старой версии"))
    print(f"applyAccess по версии {v0['version']} → {code} {problem(out)}, current={out['current']['version']}")
    print(f"на Б комментарий «{role(access(B), AUDITOR)['comment']}» — правка внешнего клиента цела")


def policy():
    print("\n== 7. Политика паролей и блокировка ==")
    reset()
    code, p, etag_ms = call(A, "GET", "/access/policy")
    print(f"GET /access/policy → {code}: pwdMinLength={p['pwdMinLength']}, pwdComplexity={p['pwdComplexity']}")
    code, out, ms = call(A, "PATCH", "/access/policy", {"pwdMinLength": 10}, {"If-Match": f'"{p["version"]}"'})
    print(f"PATCH pwdMinLength=10 → {code} за {ms:.0f} мс, на Б pwdMinLength={ok(call(B, 'GET', '/access/policy'), 200)['pwdMinLength']}")
    v0 = access()
    row = {**copy.deepcopy(user(A, "90000025-0000-4000-8000-000000000000")), "password": "Zyxwvu98"}
    code, out, _ = apply(A, v0["version"], user_set(row))
    print(f"пароль 8 знаков → {code} {problem(out)}")
    row["password"] = "Zyxwvu9876"
    code, out, _ = apply(A, v0["version"], user_set(row))
    print(f"пароль 10 знаков → {code}")
    g5 = user(A, GUARD5)
    print(f"guard5: lockedUntil={g5['lockedUntil']}")
    code, out, ms = call(A, "POST", f"/access/users/{GUARD5}/unlock")
    print(f"POST /access/users/<guard5>/unlock → {code} за {ms:.0f} мс, lockedUntil={out['lockedUntil']}")
    print(f"на Б lockedUntil={user(B, GUARD5)['lockedUntil']}; повтор → {call(A, 'POST', f'/access/users/{GUARD5}/unlock')[0]}")


STEPS = {"read": read, "apply": apply_draft, "refusals": refusals, "folders": folders,
         "manager": manager, "bypass": bypass, "policy": policy}

if __name__ == "__main__":
    names = sys.argv[1:] or list(STEPS)
    if names == ["webui"]:
        print("сброс one-domain →", reset())
        raise SystemExit
    for n in names:
        STEPS[n]()
    print("\nсброс в конце →", reset())
