#!/usr/bin/env python3
"""Эталонный набор consolem one-domain: состав, связи, uid — для набора поддельного NGP. Только чтение ../consolem.

Печатает: разделы набора и их размер; объекты units по видам; пары «вид — вид родителя»; серверы и камеры
(число, шаблон uid, камеры по serverId); ключи properties и status.observed по видам; me и права;
capabilities; uid-литералы тестов API, которые есть в наборе; число обращений к FX по файлам тестов.

Запуск из корня репозитория: python3 docs/dev-notes/работа/fixture_inventory.py [../consolem] [one-domain]
"""
import collections
import json
import os
import re
import subprocess
import sys

ROOT = os.path.abspath(sys.argv[1] if len(sys.argv) > 1 else "../consolem")
NAME = sys.argv[2] if len(sys.argv) > 2 else "one-domain"
rev = subprocess.run(["git", "-C", ROOT, "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip()
fx = json.load(open(os.path.join(ROOT, f"api/fixtures/{NAME}.json"), encoding="utf-8"))
print(f"consolem {rev}; набор api/fixtures/{NAME}.json")

print("\n== Разделы набора")
for k, v in fx.items():
    size = len(v) if isinstance(v, (list, dict)) else "-"
    print(f"{k}\t{type(v).__name__}\t{size}")

units = fx["units"]
by = {u["uid"]: u for u in units}
print(f"\n== units: {len(units)}, uid уникальны: {len(by) == len(units)}")
kinds = collections.Counter(u["kind"] for u in units)
for k, n in kinds.most_common():
    print(f"{k}\t{n}")
print("\n== Пары «вид — вид родителя (parentId)»")
for (k, p), n in sorted(collections.Counter((u["kind"], by[u["parentId"]]["kind"] if u.get("parentId") in by else None) for u in units).items(), key=str):
    print(f"{k} <- {p}\t{n}")
dangling = [u["uid"] for u in units if u.get("parentId") and u["parentId"] not in by]
print("parentId вне набора:", len(dangling))

uuid_re = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-8[0-9a-f]{3}-[0-9a-f]{12}$")
print("uid в форме UUID v4 (8-4-4-4-12, версия 4, вариант 8):", sum(1 for u in units if uuid_re.match(u["uid"])), "из", len(units))
first = collections.Counter((u["kind"], u["uid"][0]) for u in units)
print("первая цифра uid по видам:", dict(sorted(first.items())))

for kind in ("server", "camera"):
    xs = sorted(u["uid"] for u in units if u["kind"] == kind)
    print(f"\n== {kind}: {len(xs)}; первый {xs[0]}; последний {xs[-1]}")
cams = [u for u in units if u["kind"] == "camera"]
per_srv = collections.Counter(c["properties"].get("serverId") for c in cams)
print("камер с parentId = null:", sum(1 for c in cams if c.get("parentId") is None), "; камер с properties.serverId:", sum(1 for c in cams if c["properties"].get("serverId")))
print("серверов с камерами:", len([s for s in per_srv if s]), "; камер на сервер (min/max):", min(per_srv.values()), max(per_srv.values()))
print("камер в папках (folders не пуст):", sum(1 for c in cams if c.get("folders")), "; членств камер в папках:", sum(len(c.get("folders") or []) for c in cams))
srv_ids = {u["uid"] for u in units if u["kind"] == "server"}
print("serverId камер вне серверов набора:", [s for s in per_srv if s and s not in srv_ids])
streams = collections.Counter(by[u["parentId"]]["kind"] for u in units if u["kind"] == "stream")
print("потоков по виду родителя:", dict(streams), "; потоков на камеру:", dict(collections.Counter(collections.Counter(u["parentId"] for u in units if u["kind"] == "stream").values())))

print("\n== Ключи properties и status по видам")
for kind in kinds:
    props, stat, obs = set(), set(), set()
    for u in units:
        if u["kind"] != kind:
            continue
        props |= set(u.get("properties", {}))
        stat |= set(u.get("status", {}) or {})
        obs |= set(((u.get("status") or {}).get("observed") or {}))
    print(f"{kind}: properties {sorted(props)}; status {sorted(stat)}; observed {sorted(obs)}")

print("\n== kinds набора:", [k["kind"] for k in fx["kinds"]])
print("kinds без объектов в наборе:", [k["kind"] for k in fx["kinds"] if k["kind"] not in kinds])
caps = fx["reference"]["capabilities"]
print(f"capabilities: операций {len(caps['operations'])}, features {len(caps['features'])}: {caps['features']}")
me = fx["me"]["userId"]
users = fx["access"]["users"]
mu = next((u for u in users if u["id"] == me), None)
print("\n== me:", me, "login:", mu and mu["login"], "| timezone:", fx["timezone"], "| capturedAt:", fx["capturedAt"])
print("access:", {k: (len(v) if isinstance(v, list) else type(v).__name__) for k, v in fx["access"].items()})
print("пользователей с ролями:", sum(1 for u in users if u.get("roleIds")), "; включённых:", sum(1 for u in users if u.get("enabled")))
print("ключи пользователя:", sorted(users[0].keys()))
print("ключи роли:", sorted(fx["access"]["roles"][0].keys()))
other = {k: (len(v) if isinstance(v, (list, dict)) else v) for k, v in fx.items() if k in ("rules", "ruleVersions", "ruleFires", "schedules", "dayGroups", "modes", "maintenanceWindows", "journal", "streamAccounts", "archiveScans", "relays", "settings", "stand")}
print("прочие разделы:", other)

print("\n== uid-литералы в тестах API")
lit_re = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-8[0-9a-f]{3}-[0-9a-f]{12}")
ids_all = set(by) | {u["id"] for u in users} | {r["id"] for r in fx["access"]["roles"]} | {r["id"] for r in fx["rules"]}
found, absent = collections.Counter(), collections.Counter()
fxuse = {}
for name in sorted(os.listdir(os.path.join(ROOT, "tests"))):
    if not (name.startswith("api-") and name.endswith(".js")):
        continue
    text = open(os.path.join(ROOT, "tests", name), encoding="utf-8").read()
    for m in lit_re.findall(text):
        (found if m in ids_all else absent)[m] += 1
    fxuse[name] = len(re.findall(r"\bFX\.", text))
print("литералов, которые есть в наборе (units, users, roles, rules):", dict(found))
print("литералов вне набора (заведомо несуществующие или новые id):", len(absent))
print("обращений FX. по файлам:", fxuse, "всего", sum(fxuse.values()))
