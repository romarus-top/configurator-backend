#!/usr/bin/env python3
"""Волна С1: сравнение состояний до и после POST /v1/config/restore без печати значений.

Читает .run/c1/state-до.json, state-после.json (проба -c1) и копии CollectBackup
.run/c1/<узел>.backup (до) и .run/c1/after/<узел>.backup (после). Списки Kv
сравниваются без учёта порядка; печатаются только пути различий.
"""
import json
import sys

def canon(o):
    if isinstance(o, dict):
        return {k: canon(v) for k, v in o.items()}
    if isinstance(o, list):
        items = [canon(v) for v in o]
        if all(isinstance(v, dict) and "Key" in v for v in items):
            items.sort(key=lambda v: str(v["Key"]))
        return items
    return o

def flat(o, p=""):
    if isinstance(o, dict):
        for k, v in o.items():
            yield from flat(v, p + "/" + str(k))
    elif isinstance(o, list):
        for i, v in enumerate(o):
            yield from flat(v, p + f"[{i}]")
    else:
        yield p, o

d = ".run/c1"
a, b = json.load(open(f"{d}/state-до.json")), json.load(open(f"{d}/state-после.json"))
print("# python3 docs/dev-notes/работа/stand_c1_compare.py")
for k in ["jobs", "nodes", "root", "cameras", "groups", "kv", "kv_rev", "consul"]:
    x, y = a[k], b[k]
    if isinstance(x, dict):
        ch = sorted(k2 for k2 in set(x) | set(y) if x.get(k2) != y.get(k2))
        print(f"{k}: до {len(x)}, после {len(y)}, различий {len(ch)}")
        for k2 in ch:
            print(f"  {k2}" + (f": {x.get(k2)} → {y.get(k2)}" if k == "jobs" else ""))
    else:
        print(f"{k}: до {len(x)}, после {len(y)}, совпадают {sorted(x) == sorted(y)}")
for n in ["Node1", "Node2"]:
    x = dict(flat(canon(json.load(open(f"{d}/{n}.backup")))))
    y = dict(flat(canon(json.load(open(f"{d}/after/{n}.backup")))))
    ch = sorted(k for k in set(x) | set(y) if x.get(k) != y.get(k))
    print(f"CollectBackup {n}: листьев до {len(x)}, после {len(y)}, различий {len(ch)}")
    for k in ch:
        print(f"  {k} {'нет до' if k not in x else ''}{'нет после' if k not in y else ''}")
sys.exit(0)
