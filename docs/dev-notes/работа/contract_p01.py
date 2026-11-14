#!/usr/bin/env python3
"""Выжимка контракта consolem для прототипа 0.1 «Дерево».

Образец — notes/08-работа/inventory_openapi.py (только чтение). Печатает для операций 0.1: путь, строку operationId
в openapi.json, параметры (имя, обязательность, тип, enum, пределы), ответы с кодами и схемами, заголовки;
затем схемы ответов со строками в openapi.json: свойства, required, enum. Пишет только в stdout.

Запуск: python3 docs/dev-notes/работа/contract_p01.py [--spec ../consolem/api/openapi.json]
"""
import argparse
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
ap = argparse.ArgumentParser()
ap.add_argument("--spec", default=os.path.join(HERE, "..", "..", "..", "..", "consolem", "api", "openapi.json"))
args = ap.parse_args()
text = open(args.spec, encoding="utf-8").read()
spec = json.loads(text)
LINES = text.splitlines()
OPS = ["getMe", "getReference", "stream", "listUnits", "getUnit", "getTreeChildren", "getTreePaths"]
METHODS = ("get", "put", "post", "delete", "patch")


def line_of(needle, start=0):
    for i in range(start, len(LINES)):
        if needle in LINES[i]:
            return i + 1
    return None


def schema_line(name):
    # объявление схемы в components.schemas: строка с отступом 6 пробелов
    target = f'      "{name}": {{'
    comp = line_of('"schemas": {')
    return line_of(target, comp or 0)


def resolve(node):
    seen = set()
    while isinstance(node, dict) and "$ref" in node:
        ref = node["$ref"]
        if ref in seen:
            break
        seen.add(ref)
        parts = ref.lstrip("#/").split("/")
        cur = spec
        for p in parts:
            cur = cur[p.replace("~1", "/").replace("~0", "~")]
        node = cur
    return node


def refname(node):
    if isinstance(node, dict) and "$ref" in node:
        return node["$ref"].split("/")[-1]
    if isinstance(node, dict) and node.get("type") == "array":
        return "[" + (refname(node.get("items")) or "?") + "]"
    for k in ("oneOf", "anyOf", "allOf"):
        if isinstance(node, dict) and k in node:
            return k + "(" + ",".join(refname(x) or "inline" for x in node[k]) + ")"
    return None


def short(schema):
    s = resolve(schema)
    out = s.get("type", "")
    for k in ("enum", "minimum", "maximum", "maxLength", "pattern", "default", "format", "maxItems"):
        if k in s:
            v = s[k]
            out += f" {k}={json.dumps(v, ensure_ascii=False)[:120]}"
    if s.get("type") == "array":
        out += " of " + (refname(s.get("items")) or short(s.get("items", {})))
    return out


wanted = set()
total_ops = 0
for path, item in spec["paths"].items():
    for m, op in item.items():
        if m not in METHODS or not isinstance(op, dict):
            continue
        total_ops += 1
        if op.get("operationId") not in OPS:
            continue
        oid = op["operationId"]
        ln = line_of(f'"operationId": "{oid}"')
        print(f"\n### {oid}: {m.upper()} {path}  (openapi.json:{ln})")
        params = [resolve(p) for p in item.get("parameters", [])] + [resolve(p) for p in op.get("parameters", [])]
        for p in params:
            pl = line_of(f'"name": "{p["name"]}"', ln or 0)
            desc = (p.get("description") or "").replace("\n", " ")
            print(f"  param {p['in']}:{p['name']}{' (обяз.)' if p.get('required') else ''} — {short(p.get('schema', {}))} [стр. ~{pl}] {desc[:300]}")
        for code, r in op.get("responses", {}).items():
            r = resolve(r)
            for ct, body in (r.get("content") or {}).items():
                n = refname(body.get("schema", {})) or short(body.get("schema", {}))
                print(f"  {code} {ct}: {n}")
                for x in (body.get("schema", {}),):
                    nm = refname(x)
                    if nm:
                        wanted.add(nm.strip("[]"))
            if not r.get("content"):
                print(f"  {code}: {(r.get('description') or '')[:120]}")
            for h in (r.get("headers") or {}):
                print(f"    header {h}")
        d = (op.get("description") or "").replace("\n", " ")
        print(f"  описание: {d[:1500]}")

print(f"\nвсего операций в контракте: {total_ops}")

# Схемы: те, что в ответах, и вложенные на один-два уровня
EXTRA = ["UnitBrief", "Unit", "TreeNode", "TreePathsPage", "TreeChildrenPage", "UnitPage", "UnitStatus", "DomainSummary", "Problem"]
queue = list(wanted) + [x for x in EXTRA if x in spec["components"]["schemas"]]
done = []
while queue:
    n = queue.pop(0)
    if n in done or n not in spec["components"]["schemas"]:
        continue
    done.append(n)
    s = spec["components"]["schemas"][n]
    print(f"\n## схема {n} (openapi.json:{schema_line(n)})")
    if "description" in s:
        print("  описание:", s["description"].replace("\n", " ")[:900])
    if "required" in s:
        print("  required:", s["required"])
    for k in ("allOf", "oneOf", "anyOf"):
        if k in s:
            print(f"  {k}:", [refname(x) or "inline" for x in s[k]])
    for pn, ps in (s.get("properties") or {}).items():
        nm = refname(ps)
        d = (resolve(ps).get("description") if nm is None else ps.get("description")) or ""
        print(f"  .{pn}: {nm or short(ps)} — {d.replace(chr(10), ' ')[:260]}")
        if nm and len(done) < 30:
            for part in nm.replace("oneOf(", "").replace("anyOf(", "").replace("allOf(", "").strip("[])").split(","):
                if part and part != "inline":
                    queue.append(part)
print("\nсхем выведено:", len(done))

# Встроенные (inline) схемы ответов 200 у операций дерева и /units
print("\n== встроенные схемы 200 ==")
for path in ("/tree/children", "/tree/paths", "/units"):
    op = spec["paths"][path]["get"]
    sch = op["responses"]["200"]["content"]["application/json"]["schema"]
    print(f"\n{op['operationId']} 200:")
    print("  " + json.dumps(sch, ensure_ascii=False)[:2500])
for name in ("Me", "UnitBrief", "TreeNode"):
    pass
# limits справочника: idsMax, watchMax, scanPartsMax, selectMax
lim = resolve(spec["components"]["schemas"]["Reference"]["properties"]["limits"])
print("\nReference.limits required:", lim.get("required"))
for k, v in (lim.get("properties") or {}).items():
    print(f"  limits.{k}: {(v.get('description') or '')[:200]}")
