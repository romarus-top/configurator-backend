#!/usr/bin/env python3
"""Виды набора one-domain consolem (только чтение) для прототипа 0.2 «Виды и карточки».

Печатает: все виды набора (код, implements, shape, capabilities, число свойств, есть ли объекты в units);
профили; затем для видов карточек — каждое свойство схемы: тип, ограничения (minimum/maximum/enum/
pattern/maxLength…), readOnly/writeOnly, x-*-ключи; и ключи верхнего уровня описания вида.

Запуск: python3 docs/dev-notes/работа/fixture_kinds_p02.py [--consolem ../consolem] [--kinds camera,server,...]
"""
import argparse, json, os, collections
HERE = os.path.dirname(os.path.abspath(__file__))
ap = argparse.ArgumentParser()
ap.add_argument("--consolem", default=os.path.join(HERE, "..", "..", "..", "..", "consolem"))
ap.add_argument("--kinds", default="domain,server,folder,camera,stream,det,archive.local,archive.network,archive.backup,archive.edge,archive.incidents,volume")
a = ap.parse_args()
fx = json.load(open(os.path.join(os.path.abspath(a.consolem), "api/fixtures/one-domain.json"), encoding="utf-8"))
kinds = fx["kinds"]; units = fx.get("units", [])
per = collections.Counter(u["kind"] for u in units)
print(f"видов в наборе: {len(kinds)}; объектов: {len(units)}; профилей: {len(fx.get('profiles', []))}")
for k in kinds:
    props = (k.get("schema") or {}).get("properties") or {}
    print(f"  {k['kind']:34} объектов={per.get(k['kind'],0):3} shape={k.get('shape','-'):8} props={len(props):3} caps={k.get('capabilities',[])} impl={k.get('implements',[])}")
print("\nпрофили:")
for p in fx.get("profiles", []):
    print(f"  {p['id']:22} свойств={len(p.get('properties',[]))} {p.get('properties',[])}")
CONS = ("type","format","minimum","maximum","exclusiveMinimum","exclusiveMaximum","minLength","maxLength","pattern","enum","const","minItems","maxItems","multipleOf","default")
for code in a.kinds.split(","):
    k = next((x for x in kinds if x["kind"] == code), None)
    if not k: print(f"\n## {code}: нет в наборе"); continue
    sch = k.get("schema") or {}
    print(f"\n## {code}  ключи описания: {sorted(k.keys())}")
    print(f"   ключи схемы: {sorted(sch.keys())}  required={sch.get('required',[])}")
    for n, p in (sch.get("properties") or {}).items():
        c = {x: p[x] for x in CONS if x in p}
        if "enum" in c and len(c["enum"]) > 8: c["enum"] = c["enum"][:8] + ["…"]
        flags = [f for f in ("readOnly","writeOnly") if p.get(f)]
        xs = {x: p[x] for x in p if x.startswith("x-")}
        if "items" in p: c["items"] = {x: p["items"][x] for x in ("type","x-ref","enum") if x in p["items"]}
        print(f"   {n:22} {json.dumps(c, ensure_ascii=False)[:150]} {flags} {json.dumps(xs, ensure_ascii=False)[:120]}")
    for extra in ("if","then","else","allOf","oneOf","dependentSchemas"):
        if extra in sch: print(f"   [{extra}] {json.dumps(sch[extra], ensure_ascii=False)[:300]}")
