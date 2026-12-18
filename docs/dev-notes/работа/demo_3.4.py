#!/usr/bin/env python3
"""Показ этапа 3.4 через HTTP на стенде NGP (tests/demo/3.4.md, раздел 3).

Нужен стенд make stand: экземпляры А (18081), Б (18082).
Шаги — план 3.4, раздел 2.1: расписания (создать, сохранить, удалить — условие правила переходит на «Никогда»,
встроенное — 409 BUILTIN), отказы особых видов, режимы и пересечение, ручное включение «Обслуживания» с событием
objectMode на обоих экземплярах, затвор правила, снятие режима. Паролей и токенов не печатает.
"""
import copy
import datetime
import json
import sys
import threading
import time
import urllib.error
import urllib.request
import uuid

A = "http://127.0.0.1:18081"
B = "http://127.0.0.1:18082"

CAM = "2ef43646-90fc-5042-afb9-018acc0d6b54"       # «Главный вход»

CONTENT = ["name", "enabled", "logOnly", "logOnlySince", "start", "runMode", "operatorMenu", "ratePerMinute", "windowSec",
           "runAt", "repeat", "triggers", "conditions", "steps", "owner", "purpose", "serverId", "runAsRoleId", "allowChain"]
SCHEDULE = {"overrides": [], "valid": {"from": "", "to": ""}, "cycle": {"length": 4, "start": "2026-10-01", "days": []},
            "dates": [], "astro": {"window": "night", "offsetStartMin": 0, "offsetEndMin": 0, "lat": 55.75, "lon": 37.62,
                                   "utcOffsetHours": 3}, "owner": None}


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


def etag(v):
    return {"If-Match": f'"{v}"'}


def problem(out):
    s = f"{out.get('code')}"
    if out.get("field"):
        s += f" field={out['field']}"
    if out.get("params"):
        s += f" params={json.dumps(out['params'], ensure_ascii=False)}"
    return s


def status(r):
    st = r.get("status")
    return json.dumps(st, ensure_ascii=False) if st else "нет (выключено)"


def schedules(base=A):
    return ok(call(base, "GET", "/schedules"), 200)["items"]


def rule(rid, base=A):
    return ok(call(base, "GET", f"/rules/{rid}"), 200)


def iso(dt):
    return dt.strftime("%Y-%m-%dT%H:%M:%SZ")


def watch_stream(base, found, stop, name):
    req = urllib.request.Request(base + "/stream", headers={"Accept": "text/event-stream"})
    with urllib.request.urlopen(req, timeout=300) as resp:
        for line in resp:
            if stop.is_set():
                return
            line = line.decode().rstrip("\n")
            if line.startswith("data:"):
                try:
                    payload = json.loads(line[5:].strip())
                except ValueError:
                    continue
                found.append((name, time.monotonic(), payload))


def make_rule(name):
    target = {"include": [{"uid": CAM}], "exclude": [], "gone": [], "fromEvent": False}
    return {"name": name, "enabled": True, "logOnly": False, "logOnlySince": None,
            "start": "event", "runMode": "always", "operatorMenu": False, "ratePerMinute": 6, "windowSec": 0,
            "runAt": None, "repeat": "skip",
            "triggers": [{"source": "unit", "kinds": ["camera"], "event": "motion", "target": target, "match": {}}],
            "conditions": [],
            "steps": [{"type": "unitAction", "action": "record", "target": target, "params": {"duration": "min", "minutes": 10}}],
            "owner": "admin", "purpose": "показ 3.4", "serverId": None, "runAsRoleId": None, "allowChain": True}


def step_read():
    print("== 1. Расписания и режимы стенда")
    print(f"сброс → {reset()}")
    items = schedules()
    print(f"GET /schedules на А → 200: расписаний {len(items)}")
    for s in items:
        print(f"  {s['name']}: kind={s['kind']}, builtin={s['builtin']}")
    code, m, ms = call(A, "GET", "/modes")
    names = {s["id"]: s["name"] for s in items}
    print(f"GET /modes на А → {code} за {ms:.0f} мс: версия {m['version']}, режимов {len(m['items'])}")
    for x in m["items"]:
        off = "все правила" if x["off"]["all"] else (f"правила {x['off']['ruleIds']}" if x["off"]["ruleIds"] else "ничего")
        print(f"  {x['name']}: расписание {names.get(x['scheduleId'], 'только вручную')}, builtin={x['builtin']}, выключает {off}")
    for name, base in (("А", A), ("Б", B)):
        print(f"GET /modes/current на {name} → {json.dumps(ok(call(base, 'GET', '/modes/current'), 200), ensure_ascii=False)}")


def step_schedules():
    print("== 2. Расписание: создать, сохранить, удалить")
    never_item = next(x for x in schedules() if x["name"] == "Никогда" or x.get("system") == "never")
    never_id = never_item["id"]
    body = dict(copy.deepcopy(SCHEDULE), name="Ночная смена", kind="week", week=[[["22:00", "06:00"]]] * 5 + [[], []])
    code, s, ms = call(A, "POST", "/schedules", body)
    print(f"POST /schedules «Ночная смена» на А → {code} за {ms:.0f} мс: id {s['id']}, версия {s['version']}, builtin={s['builtin']}")
    put = dict(s, name="Ночная смена (будни)")
    for k in ("id", "version", "builtin"):
        put.pop(k)
    code, s2, ms = call(B, "PUT", f"/schedules/{s['id']}", put, etag(s["version"]))
    print(f"PUT на Б → {code} за {ms:.0f} мс: имя «{s2['name']}», версия {s['version']} → {s2['version']}")
    r = ok(call(A, "POST", "/rules", make_rule("Показ 3.4: расписание")), 201)
    rb = {k: copy.deepcopy(r[k]) for k in CONTENT}
    rb["conditions"] = [{"kind": "time", "scheduleId": s["id"]}]
    r = ok(call(A, "PUT", f"/rules/{r['id']}", rb, etag(r["version"])), 200)
    print(f"правило: условие «Время» → «{s2['name']}», версия правила {r['version']}")
    code, out, _ = call(A, "DELETE", f"/schedules/{s['id']}")
    print(f"DELETE без If-Match → {code} {problem(out)}")
    code, _, ms = call(A, "DELETE", f"/schedules/{s['id']}", None, etag(s2["version"]))
    print(f"DELETE с версией → {code} за {ms:.0f} мс")
    got = {}
    took = wait("условие правила на Б", lambda: got.update(r=rule(r["id"], B)) or
                got["r"]["conditions"] == [{"kind": "time", "scheduleId": never_id}])
    print(f"правило на Б через {took:.2f} с: условие {got['r']['conditions']} — «Никогда», версия {got['r']['version']}")
    code, out, _ = call(A, "DELETE", f"/schedules/{never_id}", None, etag(never_item["version"]))
    print(f"DELETE встроенного «Никогда» → {code} {problem(out)}")


def step_refusals():
    print("== 3. Особые дни и «закат — восход» не поддержаны")
    for kind, extra in (("dates", {"dates": ["2026-12-31"]}), ("astro", {})):
        body = dict(copy.deepcopy(SCHEDULE), name=f"Показ {kind}", kind=kind, week=[[]] * 7, **extra)
        code, out, _ = call(A, "POST", "/schedules", body)
        print(f"POST /schedules kind={kind} → {code} {problem(out)}")


def step_modes():
    print("== 4. Режимы: пересечение расписаний")
    m = ok(call(A, "GET", "/modes"), 200)
    work = next(x for x in m["items"] if x.get("system") == "work")
    clash = [dict(x, scheduleId=work["scheduleId"]) if x["builtin"] else x for x in m["items"]]
    code, out, _ = call(B, "PUT", "/modes", {"items": clash}, etag(m["version"]))
    print(f"PUT /modes: «Обслуживание» по расписанию «Рабочие дни» → {code} {problem(out)}")
    print(f"версия режимов после отказа: {ok(call(A, 'GET', '/modes'), 200)['version']} (была {m['version']})")


def step_manual():
    print("== 5. «Обслуживание» вручную на 10 минут; objectMode и затвор правила")
    m = ok(call(A, "GET", "/modes"), 200)
    service_id = next(x["id"] for x in m["items"] if x.get("system") == "service" or x["name"] == "Обслуживание")
    made = ok(call(A, "POST", "/rules", make_rule("Показ 3.4: охрана входа")), 201)
    print(f"POST /rules «{made['name']}» → 201: статус {status(made)}")

    found, stop = [], threading.Event()
    for name, base in (("А", A), ("Б", B)):
        threading.Thread(target=watch_stream, args=(base, found, stop, name), daemon=True).start()
    wait("stream.hello на обоих", lambda: {n for n, _, p in found if p.get("type") == "stream.hello"} == {"А", "Б"}, 5)
    until = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0) + datetime.timedelta(minutes=10)
    started = time.monotonic()
    code, cur, ms = call(B, "POST", "/modes/current", {"modeId": service_id, "until": iso(until)})
    print(f"POST /modes/current на Б «Обслуживание» до {iso(until)} → {code} за {ms:.0f} мс")
    for name, base in (("А", A), ("Б", B)):
        print(f"  GET /modes/current на {name} → {json.dumps(ok(call(base, 'GET', '/modes/current'), 200), ensure_ascii=False)}")
    wait("objectMode на обоих",
         lambda: {n for n, _, p in found if p.get("kind") == "objectMode"} == {"А", "Б"}, 10)
    for n, t, p in found:
        if p.get("kind") == "objectMode":
            print(f"  поток {n}: {p['type']} objectMode через {t - started:.2f} с")
    print(f"  статус «{made['name']}»: {status(rule(made['id'], A))}")

    code, fire, ms = call(A, "POST", f"/rules/{made['id']}/run", {"idempotencyKey": str(uuid.uuid4())})
    print(f"POST /rules/<правило>/run в режиме «Обслуживание» → {code} за {ms:.0f} мс")
    started = time.monotonic()
    code, cur, ms = call(A, "POST", "/modes/current", {"modeId": None})
    print(f"POST /modes/current на А {{modeId: null}} → {code} за {ms:.0f} мс: {json.dumps(cur, ensure_ascii=False)}")
    wait("objectMode снятия на Б",
         lambda: any(n == "Б" and p.get("kind") == "objectMode" and t > started for n, t, p in found), 10)
    print(f"  поток Б: objectMode снятия получен; статус правила: {status(rule(made['id']))}")
    stop.set()
    print(f"сброс → {reset()}")


STEPS = {"read": step_read, "schedules": step_schedules, "refusals": step_refusals, "modes": step_modes,
         "manual": step_manual}

if __name__ == "__main__":
    for name in sys.argv[1:] or list(STEPS):
        STEPS[name]()
