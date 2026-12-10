#!/usr/bin/env python3
"""Сравнение операций и схем 3.4 в ../consolem/api/openapi.json на двух пинах.

Берёт 9 операций среза 3.4 (и 10 необъявляемых — особые дни и окна), раскрывает
все $ref схем, на которые они ссылаются (транзитивно), и печатает same/CHANGED
по каждой операции и схеме; для CHANGED — пути изменившихся ключей.
Запуск: python3 docs/dev-notes/работа/p34_pin_openapi.py [старый] [новый]
"""
import json, subprocess, sys
OLD = sys.argv[1] if len(sys.argv) > 1 else "599fce7"
NEW = sys.argv[2] if len(sys.argv) > 2 else "94a5291a"
OPS = ["listSchedules", "createSchedule", "getSchedule", "putSchedule", "deleteSchedule",
       "getModes", "putModes", "getModeCurrent", "setModeCurrent",
       "listDayGroups", "createDayGroup", "getDayGroup", "putDayGroup", "deleteDayGroup",
       "listMaintenanceWindows", "createMaintenanceWindow", "getMaintenanceWindow",
       "putMaintenanceWindow", "deleteMaintenanceWindow"]
def load(rev):
    return json.loads(subprocess.run(["git", "-C", "../consolem", "show", f"{rev}:api/openapi.json"],
                                     capture_output=True, text=True, check=True).stdout)
def ops(doc):
    out = {}
    for p, item in doc["paths"].items():
        for m, op in item.items():
            if isinstance(op, dict) and op.get("operationId") in OPS:
                out[op["operationId"]] = (m.upper() + " " + p, op)
    return out
def refs(node, acc):
    if isinstance(node, dict):
        for k, v in node.items():
            if k == "$ref" and isinstance(v, str):
                acc.add(v.split("/")[-1])
            else:
                refs(v, acc)
    elif isinstance(node, list):
        for v in node:
            refs(v, acc)
def closure(doc, start):
    acc, todo = set(), set(start)
    comps = doc["components"]
    while todo:
        n = todo.pop()
        if n in acc:
            continue
        acc.add(n)
        for sect in comps.values():
            if n in sect:
                s = set(); refs(sect[n], s); todo |= s - acc
    return acc
def comp(doc, n):
    for name, sect in doc["components"].items():
        if n in sect:
            return sect[n]
def diffs(a, b, path=""):
    if type(a) != type(b):
        return [path or "/"]
    if isinstance(a, dict):
        out = []
        for k in sorted(set(a) | set(b)):
            if k not in a or k not in b:
                out.append(f"{path}/{k} {'+' if k not in a else '-'}")
            else:
                out += diffs(a[k], b[k], f"{path}/{k}")
        return out
    if isinstance(a, list):
        if len(a) != len(b):
            return [f"{path} len {len(a)}->{len(b)}"]
        out = []
        for i, (x, y) in enumerate(zip(a, b)):
            out += diffs(x, y, f"{path}[{i}]")
        return out
    return [] if a == b else [f"{path}: {str(a)[:60]!r} -> {str(b)[:60]!r}"]
A, B = load(OLD), load(NEW)
oa, ob = ops(A), ops(B)
start = set()
for o in OPS:
    if o not in ob:
        print(f"GONE    op {o}"); continue
    s = set(); refs(oa[o][1], s); refs(ob[o][1], s); start |= s
    d = diffs(oa[o][1], ob[o][1])
    print(f"{'same' if not d else 'CHANGED':8}op {o} {ob[o][0]}")
    for x in d: print("        ", x)
names = sorted(closure(A, start) | closure(B, start))
nch = 0
for n in names:
    a, b = comp(A, n), comp(B, n)
    d = diffs(a, b) if a is not None and b is not None else ["нет на одном из пинов"]
    nch += bool(d)
    print(f"{'same' if not d else 'CHANGED':8}schema {n}")
    for x in d[:15]: print("        ", x)
print(f"# операций {len(OPS)}, схем {len(names)}, изменилось схем {nch}")
