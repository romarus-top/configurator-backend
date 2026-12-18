#!/usr/bin/env python3
"""Показ этапа 3.3 через HTTP на стенде NGP (tests/demo/3.3.md, раздел 3).

Нужен стенд make stand: экземпляры А (18081), Б (18082).
Шаги — план 3.3, раздел 2.1: правила, создание, правка целиком с «Отменить» и «Вернуть версию»,
отказы, группа и порядок, ручной запуск, удаление камеры цели (gone).
Паролей и токенов не печатает.
"""
import copy
import json
import sys
import time
import urllib.error
import urllib.request
import uuid

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"

# Стенд (tests/stand/desired.json).
DOMAIN = "a5a2262b-e5d0-57de-800d-78e22220b623"
SERVER = "140d9fa4-b741-5ab1-8cde-c8c5438b74fb"
ARCHIVE = "775a8b62-efb6-5f6f-a7a0-71b8026fc99e"
CAM = "2ef43646-90fc-5042-afb9-018acc0d6b54"         # «Главный вход»
CAM2 = "2b3589c5-42af-53cb-899e-3ffda952f31e"        # «Камера 2»

CONTENT = ["name", "enabled", "logOnly", "logOnlySince", "start", "runMode", "operatorMenu", "ratePerMinute", "windowSec",
           "runAt", "repeat", "triggers", "conditions", "steps", "owner", "purpose", "serverId", "runAsRoleId", "allowChain"]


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


def key():
    return str(uuid.uuid4())


def rule(rid, base=A):
    return ok(call(base, "GET", f"/rules/{rid}"), 200)


def rules(base=A):
    return ok(call(base, "GET", "/rules"), 200)["items"]


def versions(rid, base=A):
    return ok(call(base, "GET", f"/rules/{rid}/versions"), 200)["items"]


def body(r, **over):
    out = {k: copy.deepcopy(r[k]) for k in CONTENT}
    out.update(over)
    return out


def put(base, r, b, version=None):
    return call(base, "PUT", f"/rules/{r['id']}", b, {"If-Match": f'"{version or r["version"]}"'})


def dev(*uids):
    return {"include": [{"uid": u} for u in uids], "exclude": [], "gone": [], "fromEvent": False}


def problem(out):
    s = f"{out.get('code')}"
    if out.get("field"):
        s += f" field={out['field']}"
    params = out.get("params") or {}
    for k in ("issue", "target", "reason"):
        if k in params:
            s += f" {k}={json.dumps(params[k], ensure_ascii=False)}"
    return s


def state(r):
    st = r.get("status")
    if not st:
        return "нет (выключено)"
    return st["state"] + (f" «{st['reason']}»" if st.get("reason") else "")


def make_rule(name, start="event", enabled=True, cam=CAM):
    triggers = [{"source": "unit", "kinds": ["camera"], "event": "motion", "target": dev(cam), "match": {}}] if start == "event" else []
    return {"name": name, "enabled": enabled, "logOnly": False, "logOnlySince": None,
            "start": start, "runMode": "always", "operatorMenu": start == "manual", "ratePerMinute": 6, "windowSec": 0,
            "runAt": None, "repeat": "skip",
            "triggers": triggers, "conditions": [],
            "steps": [{"type": "unitAction", "action": "record", "target": dev(cam), "params": {"duration": "min", "minutes": 10}}],
            "owner": "admin", "purpose": "показ 3.3", "serverId": None, "runAsRoleId": None, "allowChain": True}


def read():
    print("\n== 1. Правила стенда ==")
    print("сброс →", reset())
    code, page, ms = call(A, "GET", "/rules")
    print(f"GET /rules на А → {code} за {ms:.0f} мс: правил {len(page['items'])}")
    for r in sorted(page["items"], key=lambda x: x["order"]):
        print(f"  {r['order']}. {r['name']}: enabled={r['enabled']}, start={r['start']}, статус {state(r)}")


def create():
    print("\n== 2. Создать правило ==")
    code, r, ms = call(A, "POST", "/rules", make_rule("Показ 3.3: движение у входа"))
    assert code == 201, (code, r)
    print(f"POST /rules на А → {code} за {ms:.0f} мс: id {r['id']}, версия {r['version']}, порядок {r['order']}, статус {state(r)}")
    h = versions(r["id"], B)
    print(f"история на Б: {[(v['number'], v['by'], (v['note'] or {}).get('code')) for v in h]}")
    return r


def edit():
    print("\n== 3. Правка целиком, «Отменить», «Вернуть версию» ==")
    r0 = ok(call(A, "POST", "/rules", make_rule("Показ 3.3: правка")), 201)
    h0 = versions(r0["id"])
    steps = [{"control": "wait", "sec": 5}] + r0["steps"]
    code, r1, ms = put(A, r0, body(r0, name="Ночь — вход", steps=steps))
    print(f"PUT /rules на А → {code} за {ms:.0f} мс: версия {r0['version']} → {r1['version']}, changedBy={r1['changedBy']}")
    t = wait("версия на Б", lambda: rule(r0["id"], B)["version"] == r1["version"])
    rb = rule(r0["id"], B)
    print(f"на Б через {t:.2f} с: «{rb['name']}», шагов {len(rb['steps'])}")
    h1 = versions(r0["id"], B)
    print(f"история: строк {len(h0)} → {len(h1)}, последняя №{h1[-1]['number']} «{h1[-1]['rule']['name']}»")
    code, r2, _ = put(A, r1, body(r0, historyNote={"code": "undo", "params": {"number": h1[-1]["number"]}}))
    h2 = versions(r0["id"])
    print(f"«Отменить» → {code}: версия {r2['version']}, имя «{r2['name']}», строк истории {len(h2)}")
    first = h2[0]
    code, r3, _ = put(A, r2, {**first["rule"], "historyNote": {"code": "restore", "params": {"number": first["number"]}}})
    h3 = versions(r0["id"])
    print(f"«Вернуть версию {first['number']}» → {code}: версия {r3['version']}, имя «{r3['name']}», пометка {h3[-1]['note']}")


def refusals():
    print("\n== 4. Отказы ==")
    r0 = ok(call(A, "POST", "/rules", make_rule("Показ 3.3: отказы")), 201)
    ask = {"control": "ask", "text": "Включить сирену?", "roleId": None, "sec": 30, "default": "no", "yes": [], "no": []}
    code, out, _ = put(A, r0, body(r0, steps=r0["steps"] + [ask]))
    print(f"включённое правило с шагом ask → {code} {problem(out)}")
    code, r1, _ = put(A, r0, body(r0, enabled=False, steps=r0["steps"] + [ask]))
    print(f"выключенное с тем же шагом → {code}, статус {state(r1)}, шаг ask в записи: {any(s.get('control') == 'ask' for s in r1['steps'])}")
    code, out, _ = put(A, r0, body(r0, name="по старой версии"))
    print(f"PUT по версии {r0['version']} после записи {r1['version']} → {code} {problem(out)}")


def group():
    print("\n== 5. Группой: выключить и включить, порядок ==")
    a = ok(call(A, "POST", "/rules", make_rule("Показ 3.3: группа A")), 201)
    b = ok(call(A, "POST", "/rules", make_rule("Показ 3.3: группа B")), 201)
    code, out, ms = call(A, "POST", "/rules/update", {"idempotencyKey": key(), "items": [
        {"ruleId": a["id"], "version": a["version"], "set": {"enabled": False}},
        {"ruleId": b["id"], "version": b["version"], "set": {"enabled": False}}]})
    print(f"POST /rules/update (выключить 2) → {code} за {ms:.0f} мс: done {len(out['done'])}, failed {len(out['failed'])}")
    a1, b1 = out["done"]
    code, out, _ = call(A, "POST", "/rules/update", {"idempotencyKey": key(), "items": [
        {"ruleId": a1["id"], "version": a1["version"], "set": {"enabled": True}},
        {"ruleId": b1["id"], "version": "stale", "set": {"enabled": True}}]})
    print(f"включить по устаревшей версии → {code}: done {[r['name'] for r in out['done']]}, failed {[x['code'] for x in out['failed']]}")
    a2, b2 = rule(a["id"]), rule(b["id"])
    code, out, ms = call(A, "POST", "/rules/reorder", {"items": [
        {"ruleId": a2["id"], "version": a2["version"], "order": b2["order"]},
        {"ruleId": b2["id"], "version": b2["version"], "order": a2["order"]}]})
    print(f"POST /rules/reorder → {code} за {ms:.0f} мс: порядок {a2['order']},{b2['order']} → {[r['order'] for r in out['items']]}")


def run():
    print("\n== 6. Запустить ручное правило ==")
    gate = ok(call(A, "POST", "/rules", make_rule("Показ 3.3: ручное", start="manual")), 201)
    k = key()
    code, f, ms = call(A, "POST", f"/rules/{gate['id']}/run", {"idempotencyKey": k})
    print(f"POST /rules/<id>/run → {code} за {ms:.0f} мс: fireId {f['id']}, by={f['by']}, result={f['result']}, шагов {len(f['steps'])}")
    code, f2, _ = call(A, "POST", f"/rules/{gate['id']}/run", {"idempotencyKey": k})
    print(f"повтор с тем же idempotencyKey → {code}, тот же fireId: {f2['id'] == f['id']}")
    off = ok(call(A, "POST", "/rules", make_rule("Показ 3.3: выключенное", start="manual", enabled=False)), 201)
    code, out, _ = call(A, "POST", f"/rules/{off['id']}/run", {"idempotencyKey": key()})
    print(f"выключенное → {code} {problem(out)}")


def gone():
    print("\n== 7. Удалить камеру цели ==")
    cr = ok(call(A, "POST", "/units", {"idempotencyKey": key(), "items": [{
        "kind": "camera", "name": "Показ 3.3 временная", "domainId": DOMAIN,
        "properties": {"archiveId": ARCHIVE, "serverId": SERVER, "ip": "127.0.0.1", "port": 80,
                       "vendor": "Virtual", "model": "Virtual", "login": "root", "password": "demo-password"},
        "children": [{"kind": "det", "name": "Детектор движения", "properties": {"detectorKind": "motion"}}]}]}), 200)
    tmp_uid = cr["done"][0]["units"][0]["uid"]
    r0 = ok(call(A, "POST", "/rules", make_rule("Показ 3.3: цель", cam=tmp_uid)), 201)
    cam = ok(call(A, "GET", f"/units/{tmp_uid}"), 200)
    code, out, ms = call(A, "POST", "/objects/delete", {"idempotencyKey": key(), "items": [{"id": tmp_uid, "version": cam["version"]}]})
    print(f"POST /objects/delete камеры → {code} за {ms:.0f} мс: done {len(out.get('done') or [])}")
    wait("новая версия правила", lambda: rule(r0["id"], B)["version"] != r0["version"], 10)
    r1 = rule(r0["id"], B)
    tgt = r1["steps"][0]["target"]
    print(f"правило на Б: версия {r0['version']} → {r1['version']}, include {[t.get('uid') for t in tgt['include']]}, gone {tgt['gone']}")


STEPS = {"read": read, "create": create, "edit": edit, "refusals": refusals, "group": group, "run": run, "gone": gone}

if __name__ == "__main__":
    names = sys.argv[1:] or list(STEPS)
    if names == ["webui"]:
        print("сброс →", reset())
        raise SystemExit
    for n in names:
        STEPS[n]()
    print("\nсброс в конце →", reset())
