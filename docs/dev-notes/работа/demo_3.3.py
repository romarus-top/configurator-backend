#!/usr/bin/env python3
"""Показ этапа 3.3 через HTTP на поддельном NGP (tests/demo/3.3.md, раздел 3).

Нужен стенд make run2: экземпляры А (18081), Б (18082), управление подделки 21110.
Шаги — план 3.3, раздел 2.1: правила набора, создание, правка целиком с «Отменить» и «Вернуть версию»,
отказы, группа и порядок, ручной запуск, правка макроса мимо бакенда, удаление камеры цели (gone).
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
CONTROL = "http://127.0.0.1:21110"

# Набор one-domain (tests/fakengp/data/one-domain.json).
NIGHT = "70000001-0000-4000-8000-000000000000"       # «Охрана входа ночью»: движение → запись
PERIMETER = "70000003-0000-4000-8000-000000000000"   # «Тревога на периметре»
GATE = "70000005-0000-4000-8000-000000000000"        # «Открыть шлагбаум»: ручное
CAM = "30000013-0000-4000-8000-000000000000"         # камера входа
CAM2 = "30000041-0000-4000-8000-000000000000"        # вторая камера шага записи «Охраны входа ночью»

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


def reset(act_as=None):
    body = {"fixture": "one-domain", "freezeClock": False}
    if act_as:
        body["actAs"] = act_as
    code, out, ms = call(A, "POST", "/test/reset", body)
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


def macros():
    return ok(call(CONTROL, "GET", "/control/macros"), 200)


def macro(guid):
    return next((m for m in macros()["macros"] if m["guid"] == guid), None)


def read():
    print("\n== 1. Правила набора ==")
    print("сброс one-domain →", reset())
    code, page, ms = call(A, "GET", "/rules")
    print(f"GET /rules на А → {code} за {ms:.0f} мс: правил {len(page['items'])}")
    for r in sorted(page["items"], key=lambda x: x["order"]):
        print(f"  {r['order']}. {r['name']}: enabled={r['enabled']}, start={r['start']}, статус {state(r)}")
    ms_ = sorted(m["guid"] for m in macros()["macros"])
    print(f"макросов в подделке {len(ms_)}, у каждого правила свой макрос: {all(r['id'] in ms_ for r in page['items'])}")


def create():
    print("\n== 2. Создать правило ==")
    reset()
    new = {"name": "Показ 3.3: движение у входа", "enabled": True, "logOnly": False, "logOnlySince": None,
           "start": "event", "runMode": "always", "operatorMenu": False, "ratePerMinute": 6, "windowSec": 0,
           "runAt": None, "repeat": "skip",
           "triggers": [{"source": "unit", "kinds": ["camera"], "event": "motion", "target": dev(CAM), "match": {}}],
           "conditions": [],
           "steps": [{"type": "unitAction", "action": "record", "target": dev(CAM), "params": {"duration": "min", "minutes": 10}},
                     {"type": "unitAction", "action": "alarm", "target": dev(CAM), "params": {"priority": "high", "text": "Движение у входа"}}],
           "owner": "admin", "purpose": "показ 3.3", "serverId": None, "runAsRoleId": None, "allowChain": True}
    code, r, ms = call(A, "POST", "/rules", new)
    if code != 201:
        print(f"POST /rules → {code} {problem(r)}")
        return
    print(f"POST /rules на А → {code} за {ms:.0f} мс: id {r['id']}, версия {r['version']}, порядок {r['order']}, статус {state(r)}")
    print(f"  createdBy={r['createdBy']}, createdAt={r['createdAt']}, changedBy={r['changedBy']}")
    h = versions(r["id"], B)
    print(f"история на Б: {[(v['number'], v['by'], (v['note'] or {}).get('code')) for v in h]}")
    m = macro(r["id"])
    print(f"макрос в подделке: «{m['name']}», включён {m['mode'].get('enabled')}, шагов {len(m.get('rules') or {})}")


def edit():
    print("\n== 3. Правка целиком, «Отменить», «Вернуть версию» ==")
    reset()
    r0 = rule(NIGHT)
    h0 = versions(NIGHT)
    steps = [{"control": "wait", "sec": 5}] + r0["steps"]
    code, r1, ms = put(A, r0, body(r0, name="Ночь — вход", steps=steps))
    print(f"PUT /rules/<Охрана входа ночью> на А → {code} за {ms:.0f} мс: версия {r0['version']} → {r1['version']}, changedBy={r1['changedBy']}")
    t = wait("версия на Б", lambda: rule(NIGHT, B)["version"] == r1["version"])
    rb = rule(NIGHT, B)
    print(f"на Б через {t:.2f} с: «{rb['name']}», шагов {len(rb['steps'])}")
    h1 = versions(NIGHT, B)
    print(f"история: строк {len(h0)} → {len(h1)}, последняя №{h1[-1]['number']} «{h1[-1]['rule']['name']}», автор {h1[-1]['by']}")
    code, r2, _ = put(A, r1, body(r0, historyNote={"code": "undo", "params": {"number": h1[-1]["number"]}}))
    h2 = versions(NIGHT)
    print(f"«Отменить» → {code}: версия {r2['version']}, имя «{r2['name']}», строк истории {len(h2)}, changedAt прежний: {r2['changedAt'] == r0['changedAt']}")
    first = h2[0]
    code, r3, _ = put(A, r2, {**first["rule"], "historyNote": {"code": "restore", "params": {"number": first["number"]}}})
    h3 = versions(NIGHT)
    print(f"«Вернуть версию {first['number']}» → {code}: версия {r3['version']}, имя «{r3['name']}», пометка {h3[-1]['note']}")
    print(f"версии не повторяются: {len({r0['version'], r1['version'], r2['version'], r3['version']}) == 4}")


def refusals():
    print("\n== 4. Отказы ==")
    reset()
    r0 = rule(NIGHT)
    ask = {"control": "ask", "text": "Включить сирену?", "roleId": None, "sec": 30, "default": "no", "yes": [], "no": []}
    code, out, _ = put(A, r0, body(r0, steps=r0["steps"] + [ask]))
    print(f"включённое правило с шагом ask → {code} {problem(out)}")
    code, r1, _ = put(A, r0, body(r0, enabled=False, steps=r0["steps"] + [ask]))
    print(f"выключенное с тем же шагом → {code}, статус {state(r1)}, шаг ask в записи: {any(s.get('control') == 'ask' for s in r1['steps'])}")
    m = macro(NIGHT)
    print(f"  макрос выключен: {not m['mode'].get('enabled')}")
    code, out, _ = put(A, r0, body(r0, name="по старой версии"))
    print(f"PUT по версии {r0['version']} после записи {r1['version']} → {code} {problem(out)}")
    print("сброс actAs olga (роль без права на камеру входа) →", reset("olga"))
    code, out, _ = call(A, "POST", "/rules", body(r0, name="olga: запись входа", enabled=False))
    print(f"olga: POST /rules с камерой входа → {code} {problem(out)}")
    print(f"правил после отказа: {len(rules())} — не записано")
    m_names = [m["name"] for m in macros()["macros"]]
    print(f"макроса «olga: запись входа» в подделке нет: {'olga: запись входа' not in m_names}")
    reset()


def group():
    print("\n== 5. Группой: выключить и включить, порядок ==")
    reset()
    a, b = rule(NIGHT), rule(PERIMETER)
    code, out, ms = call(A, "POST", "/rules/update", {"idempotencyKey": key(), "items": [
        {"ruleId": a["id"], "version": a["version"], "set": {"enabled": False}},
        {"ruleId": b["id"], "version": b["version"], "set": {"enabled": False}}]})
    print(f"POST /rules/update (выключить 2) → {code} за {ms:.0f} мс: done {len(out['done'])}, failed {len(out['failed'])}")
    a1, b1 = out["done"]
    print(f"  статусы: {state(a1)}, {state(b1)}; макросы выключены: {not macro(NIGHT)['mode'].get('enabled')}, {not macro(PERIMETER)['mode'].get('enabled')}")
    code, out, _ = call(A, "POST", "/rules/update", {"idempotencyKey": key(), "items": [
        {"ruleId": a1["id"], "version": a1["version"], "set": {"enabled": True}},
        {"ruleId": b1["id"], "version": "stale", "set": {"enabled": True}}]})
    print(f"включить «{a1['name']}» и «{b1['name']}» по устаревшей версии → {code}: done {[r['name'] for r in out['done']]}, failed {[x['code'] for x in out['failed']]}")
    h = versions(NIGHT)
    print(f"  строка истории за смену состояния: {h[-1]['note']}")
    a2, b2 = rule(NIGHT), rule(PERIMETER)
    code, out, ms = call(A, "POST", "/rules/reorder", {"items": [
        {"ruleId": a2["id"], "version": a2["version"], "order": b2["order"]},
        {"ruleId": b2["id"], "version": b2["version"], "order": a2["order"]}]})
    print(f"POST /rules/reorder → {code} за {ms:.0f} мс: порядок {a2['order']},{b2['order']} → {[r['order'] for r in out['items']]}")
    print(f"  на Б: {[(r['name'], r['order']) for r in sorted(rules(B), key=lambda x: x['order'])[:3]]}")
    print(f"  порядок строку истории не пишет: {len(versions(NIGHT)) == len(h)}")


def run():
    print("\n== 6. Запустить ручное правило ==")
    reset()
    before = len((macros()["launches"] or []))
    k = key()
    code, f, ms = call(A, "POST", f"/rules/{GATE}/run", {"idempotencyKey": k})
    print(f"POST /rules/<Открыть шлагбаум>/run → {code} за {ms:.0f} мс: fireId {f['id']}, by={f['by']}, result={f['result']}, шагов {len(f['steps'])}")
    launches = (macros()["launches"] or [])
    print(f"запусков LaunchMacro в подделке: {before} → {len(launches)}, последний guid — правило: {launches[-1]['guid'] == GATE}")
    code, f2, _ = call(A, "POST", f"/rules/{GATE}/run", {"idempotencyKey": k})
    print(f"повтор с тем же idempotencyKey → {code}, тот же fireId: {f2['id'] == f['id']}, запусков {len(macros()['launches'])}")
    off = next(r for r in rules() if not r["enabled"])
    code, out, _ = call(A, "POST", f"/rules/{off['id']}/run", {"idempotencyKey": key()})
    print(f"выключенное «{off['name']}» → {code} {problem(out)}")


def bypass():
    print("\n== 7. Правка макроса мимо бакенда ==")
    reset()
    r0 = rule(NIGHT)
    m = macro(NIGHT)
    m["name"] = "правка внешнего клиента"
    code, _, _ = call(CONTROL, "POST", "/control/macros", {"bypassEdit": {"guid": NIGHT, "macro": m}})
    print(f"ручка подделки bypassEdit (имя макроса) → {code}")
    t = wait("версия после правки мимо бакенда", lambda: rule(NIGHT, B)["version"] != r0["version"], 10)
    r1 = rule(NIGHT, B)
    print(f"на Б через {t:.2f} с: версия {r0['version']} → {r1['version']}, статус {state(r1)}, имя правила «{r1['name']}»")
    code, out, _ = put(A, r0, body(r0, name="по старой версии"))
    print(f"PUT по версии {r0['version']} → {code} {problem(out)}")


def gone():
    print("\n== 8. Удалить камеру цели ==")
    reset()
    r0 = rule(NIGHT)
    named = [v["number"] for v in versions(NIGHT) if any(t.get("uid") == CAM2 for t in v["rule"]["steps"][0]["target"]["include"])]
    cam = ok(call(A, "GET", f"/units/{CAM2}"), 200)
    print(f"камера «{cam['name']}» в шаге записи «{r0['name']}»: {any(t.get('uid') == CAM2 for t in r0['steps'][0]['target']['include'])}")
    code, out, ms = call(A, "POST", "/objects/delete", {"idempotencyKey": key(), "items": [{"id": CAM2, "version": cam["version"]}]})
    print(f"POST /objects/delete камеры → {code} за {ms:.0f} мс: done {len(out.get('done') or [])}")
    wait("новая версия правила", lambda: rule(NIGHT, B)["version"] != r0["version"], 10)
    r1 = rule(NIGHT, B)
    tgt = r1["steps"][0]["target"]
    print(f"правило на Б: версия {r0['version']} → {r1['version']}, include {[t.get('uid') for t in tgt['include']]}, gone {tgt['gone']}")
    h = versions(NIGHT, B)
    gone_in = [v["number"] for v in h if cam["name"] in v["rule"]["steps"][0]["target"]["gone"]]
    left = [v["number"] for v in h if any(t.get("uid") == CAM2 for t in v["rule"]["steps"][0]["target"]["include"])]
    print(f"история на Б: строк {len(h)}; камеру называли версии {named}, теперь она в gone у {gone_in}, в include — у {left or 'ни одной'}")
    m = json.dumps(macro(NIGHT), ensure_ascii=False)
    print(f"макрос перекомпилирован без камеры: {CAM2 not in m}")


STEPS = {"read": read, "create": create, "edit": edit, "refusals": refusals, "group": group,
         "run": run, "bypass": bypass, "gone": gone}

if __name__ == "__main__":
    names = sys.argv[1:] or list(STEPS)
    if names == ["webui"]:
        print("сброс one-domain →", reset())
        raise SystemExit
    for n in names:
        STEPS[n]()
    print("\nсброс в конце →", reset())
