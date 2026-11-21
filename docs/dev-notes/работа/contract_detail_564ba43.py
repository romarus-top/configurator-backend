#!/usr/bin/env python3
"""Подробная разница 590e3cc → 564ba43 у объявленных бакендом операций: параметры и
изменённые свойства схем (для плана этапа 1.3а). Дополняет consolem_diff_564ba43.py,
который только называет изменённые части.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/contract_detail_564ba43.py
"""
import json
import subprocess

OLD, NEW = "590e3cc", "564ba43"
OPS = ["getTreeChildren", "getTreePaths", "listUnits", "getKind", "deleteUnit"]
PROPS = {
    "TreeNode": ["id", "kind"], "TreePath": ["chains"], "TreePathStep": ["kind"],
    "Unit": ["capabilities", "domainId"], "UnitBrief": ["domainId", "subtype"],
    "UnitStatus": ["observed"], "UnitMoveRequest": ["params"], "StreamMessage": ["layout", "type"],
    "UnitKind": ["kind", "setupUi", "shape"], "Profile": ["properties", "status"],
    "KindsList": ["profiles"],
}


def spec(rev):
    out = subprocess.run(["git", "-C", "../consolem", "show", f"{rev}:api/openapi.json"],
                         capture_output=True, text=True, check=True).stdout
    return json.loads(out)


def ops(s):
    res = {}
    for path, item in s["paths"].items():
        for m, op in item.items():
            if isinstance(op, dict) and "operationId" in op:
                res[op["operationId"]] = (m.upper(), path, op)
    return res


def params(s, op):
    out = {}
    for p in op.get("parameters", []):
        if "$ref" in p:
            p = s["components"]["parameters"][p["$ref"].split("/")[-1]]
        out[p["name"]] = {k: v for k, v in p.items() if k in ("in", "required", "schema")}
        out[p["name"]]["description"] = (p.get("description") or "")[:400]
    return out


def show(v):
    return json.dumps(v, ensure_ascii=False)[:700]


def main():
    a, b = spec(OLD), spec(NEW)
    oa, ob = ops(a), ops(b)
    for name in OPS:
        print(f"== {name}: {oa[name][0]} {oa[name][1]} -> {ob[name][0]} {ob[name][1]}")
        pa, pb = params(a, oa[name][2]), params(b, ob[name][2])
        for k in sorted(set(pa) | set(pb)):
            if pa.get(k) != pb.get(k):
                print(f"  параметр {k}:\n    было  {show(pa.get(k))}\n    стало {show(pb.get(k))}")
    for sch, props in PROPS.items():
        sa = a["components"]["schemas"].get(sch, {}).get("properties", {})
        sb = b["components"]["schemas"].get(sch, {}).get("properties", {})
        for p in props:
            if sa.get(p) != sb.get(p):
                print(f"== {sch}.{p}:\n    было  {show(sa.get(p))}\n    стало {show(sb.get(p))}")


if __name__ == "__main__":
    main()
