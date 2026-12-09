#!/usr/bin/env python3
"""Сводка различий consolem 599fce7 → c7fa9def для смены пина.

Читает обе ревизии через git show, рабочее дерево consolem не меняет.
Печатает количества и различия операций, схем, набора one-domain и reference.
"""
import hashlib
import json
import re
import subprocess
from collections import Counter
from pathlib import Path

OLD = "599fce7"
NEW = "c7fa9def"
C = "../consolem"
METHODS = ("get", "post", "put", "patch", "delete", "head", "options")


def show(rev, path):
    return subprocess.run(["git", "-C", C, "show", f"{rev}:{path}"],
                          check=True, capture_output=True, text=True).stdout


def load(rev, path):
    return json.loads(show(rev, path))


def compact(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def operations(doc):
    out = {}
    for path, item in doc["paths"].items():
        for method in METHODS:
            if method in item:
                op = item[method]
                out[op["operationId"]] = (method.upper(), path, op, item.get("parameters", []))
    return out


def operation_diff(a, ap, b, bp):
    parts = []
    for field in ("parameters", "requestBody", "responses"):
        av, bv = a.get(field), b.get(field)
        if field == "parameters":
            av, bv = (av or []) + ap, (bv or []) + bp
        if compact(av) == compact(bv):
            continue
        if field == "responses":
            aa, bb = av or {}, bv or {}
            detail = []
            if set(bb) - set(aa):
                detail.append("+" + ",".join(sorted(set(bb) - set(aa))))
            if set(aa) - set(bb):
                detail.append("-" + ",".join(sorted(set(aa) - set(bb))))
            changed = sorted(code for code in set(aa) & set(bb) if compact(aa[code]) != compact(bb[code]))
            if changed:
                detail.append("~" + ",".join(changed))
            parts.append(field + "[" + " ".join(detail) + "]")
        else:
            parts.append(field)
    for field in ("description", "summary", "deprecated", "x-bridge"):
        if compact(a.get(field)) != compact(b.get(field)):
            parts.append(field)
    return parts


def schema_diff(a, b):
    parts = []
    pa, pb = a.get("properties") or {}, b.get("properties") or {}
    ra, rb = set(a.get("required") or []), set(b.get("required") or [])
    ea, eb = set(a.get("enum") or []), set(b.get("enum") or [])
    if set(pb) - set(pa):
        parts.append("properties +" + ",".join(sorted(set(pb) - set(pa))))
    if set(pa) - set(pb):
        parts.append("properties -" + ",".join(sorted(set(pa) - set(pb))))
    changed = sorted(key for key in set(pa) & set(pb) if compact(pa[key]) != compact(pb[key]))
    if changed:
        parts.append("properties ~" + ",".join(changed))
    if rb - ra:
        parts.append("required +" + ",".join(sorted(rb - ra)))
    if ra - rb:
        parts.append("required -" + ",".join(sorted(ra - rb)))
    if eb - ea:
        parts.append("enum +" + ",".join(sorted(eb - ea)))
    if ea - eb:
        parts.append("enum -" + ",".join(sorted(ea - eb)))
    if not parts:
        parts.append("вложенные ключи, описание или другое")
    return "; ".join(parts)


def declared():
    src = Path("internal/caps/caps.go").read_text(encoding="utf-8")
    block = re.search(r"var Declared = \[\]string\{(.*?)\n\}", src, re.S).group(1)
    return re.findall(r'"([A-Za-z]+)"', block)


def print_tree_diff(label, a, b, prefix=""):
    keys = sorted(set(a) | set(b))
    for key in keys:
        path = f"{prefix}.{key}" if prefix else key
        if key not in a:
            print(f"  + {path}")
        elif key not in b:
            print(f"  - {path}")
        elif compact(a[key]) == compact(b[key]):
            continue
        elif isinstance(a[key], dict) and isinstance(b[key], dict):
            print_tree_diff(label, a[key], b[key], path)
        else:
            print(f"  ~ {path}")


def main():
    old, new = load(OLD, "api/openapi.json"), load(NEW, "api/openapi.json")
    oo, no = operations(old), operations(new)
    print(f"VERSION {OLD}={old['info']['version']} {NEW}={new['info']['version']}")
    print(f"COUNTS operations {len(oo)}->{len(no)} schemas {len(old['components']['schemas'])}->{len(new['components']['schemas'])}")
    added, removed = sorted(set(no) - set(oo)), sorted(set(oo) - set(no))
    moved = sorted(key for key in set(oo) & set(no) if oo[key][:2] != no[key][:2])
    print(f"OPERATIONS added={len(added)} removed={len(removed)} moved={len(moved)}")
    for key in added:
        print(f"  + {key}: {no[key][0]} {no[key][1]} | {no[key][2].get('summary', '')}")
    for key in removed:
        print(f"  - {key}: {oo[key][0]} {oo[key][1]}")
    for key in moved:
        print(f"  ~ {key}: {oo[key][:2]} -> {no[key][:2]}")
    changed_ops = []
    for key in sorted(set(oo) & set(no)):
        parts = operation_diff(oo[key][2], oo[key][3], no[key][2], no[key][3])
        if parts:
            changed_ops.append(key)
            print(f"  ~ {key}: {', '.join(parts)}")
    print(f"OPERATIONS changed={len(changed_ops)}")

    os, ns = old["components"]["schemas"], new["components"]["schemas"]
    sa, sr = sorted(set(ns) - set(os)), sorted(set(os) - set(ns))
    print(f"SCHEMAS added={len(sa)} removed={len(sr)}")
    for name in sa:
        print(f"  + {name}")
    for name in sr:
        print(f"  - {name}")
    changed_schemas = []
    for name in sorted(set(os) & set(ns)):
        if compact(os[name]) != compact(ns[name]):
            changed_schemas.append(name)
            print(f"  ~ {name}: {schema_diff(os[name], ns[name])}")
    print(f"SCHEMAS changed={len(changed_schemas)}")

    print("DECLARED")
    for key in declared():
        if key not in no:
            print(f"  ! {key}: отсутствует в {NEW}")
        elif key not in oo:
            print(f"  + {key}: новая для {OLD}")
        elif key in changed_ops:
            print(f"  ~ {key}: {', '.join(operation_diff(oo[key][2], oo[key][3], no[key][2], no[key][3]))}")
        else:
            print(f"  = {key}")

    fo, fn = load(OLD, "api/fixtures/one-domain.json"), load(NEW, "api/fixtures/one-domain.json")
    uo = {u["uid"]: u for u in fo["units"]}
    un = {u["uid"]: u for u in fn["units"]}
    changed_units = sorted(uid for uid in set(uo) & set(un) if compact(uo[uid]) != compact(un[uid]))
    print(f"FIXTURE units {len(uo)}->{len(un)} added={len(set(un)-set(uo))} removed={len(set(uo)-set(un))} changed={len(changed_units)}")
    print(f"FIXTURE added_kinds {dict(sorted(Counter(un[uid]['kind'] for uid in set(un)-set(uo)).items()))}")
    print(f"FIXTURE changed_kinds {dict(sorted(Counter(un[uid]['kind'] for uid in changed_units).items()))}")
    for uid in sorted(set(un) - set(uo)):
        print(f"  + {uid} kind={un[uid].get('kind')} name={un[uid].get('name')}")
    print("FIXTURE sections_changed " + ",".join(key for key in sorted(set(fo) | set(fn)) if compact(fo.get(key)) != compact(fn.get(key))))
    po = {p["id"]: p for p in fo["profiles"]}
    pn = {p["id"]: p for p in fn["profiles"]}
    print(f"PROFILES count {len(po)}->{len(pn)} added={len(set(pn)-set(po))} removed={len(set(po)-set(pn))}")
    for pid in sorted(set(po) | set(pn)):
        if pid not in po:
            print(f"  + {pid} version={pn[pid].get('version')}")
        elif pid not in pn:
            print(f"  - {pid}")
        elif compact(po[pid]) != compact(pn[pid]):
            print(f"  ~ {pid} version={po[pid].get('version')}->{pn[pid].get('version')}")

    print("REFERENCE capabilities")
    print_tree_diff("reference.capabilities", fo["reference"].get("capabilities", {}), fn["reference"].get("capabilities", {}))
    print("REFERENCE top_level")
    print_tree_diff("reference", fo["reference"], fn["reference"])

    for label, rev, remote, local in (
        ("openapi", NEW, "api/openapi.json", "api/openapi.json"),
        ("fixture", NEW, "api/fixtures/one-domain.json", "tests/fakengp/data/one-domain.json"),
    ):
        data = show(rev, remote).encode()
        current = Path(local).read_bytes()
        print(f"SNAPSHOT {label} new_sha256={hashlib.sha256(data).hexdigest()} current_matches={data == current}")
    reference = (json.dumps(fn["reference"], ensure_ascii=False, indent=2) + "\n").encode()
    print(f"SNAPSHOT reference new_sha256={hashlib.sha256(reference).hexdigest()} current_matches={reference == Path('internal/caps/reference.json').read_bytes()}")


if __name__ == "__main__":
    main()
