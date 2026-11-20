#!/usr/bin/env python3
"""Разница контракта consolem между пином 590e3cc и новой ревизией (по умолчанию 564ba43).

Читает файлы только через `git show`, рабочее дерево consolem не трогает.
Печатает:
  1) версии и количества операций и схем;
  2) операции добавленные, снятые и с изменённым путём или методом;
  3) для операций, которые объявляет бакенд (internal/caps/caps.go, Declared),
     что изменилось в определении и в схемах, достижимых по $ref;
  4) ответы служебных операций /test/*;
  5) разницу набора one-domain: виды объектов, число объектов, профили.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/consolem_diff_564ba43.py [старый [новый]]
"""
import json
import re
import subprocess
import sys

OLD = sys.argv[1] if len(sys.argv) > 1 else "590e3cc"
NEW = sys.argv[2] if len(sys.argv) > 2 else "564ba43"
CONSOLEM = "../consolem"
METHODS = ("get", "post", "put", "patch", "delete", "head", "options")


def show(rev, path):
    return subprocess.run(["git", "-C", CONSOLEM, "show", f"{rev}:{path}"],
                          check=True, capture_output=True, text=True).stdout


def declared():
    src = open("internal/caps/caps.go", encoding="utf-8").read()
    block = re.search(r"var Declared = \[\]string\{(.*?)\n\}", src, re.S).group(1)
    return re.findall(r'"([A-Za-z]+)"', block)


def ops(doc):
    out = {}
    for p, item in doc["paths"].items():
        for m in METHODS:
            if m in item:
                o = item[m]
                out[o["operationId"]] = (m.upper(), p, o, item.get("parameters", []))
    return out


def refs(node, acc):
    if isinstance(node, dict):
        r = node.get("$ref")
        if isinstance(r, str) and r.startswith("#/components/schemas/"):
            acc.add(r.rsplit("/", 1)[1])
        for v in node.values():
            refs(v, acc)
    elif isinstance(node, list):
        for v in node:
            refs(v, acc)
    return acc


def closure(doc, names):
    schemas = doc["components"]["schemas"]
    seen, todo = set(), list(names)
    while todo:
        n = todo.pop()
        if n in seen or n not in schemas:
            continue
        seen.add(n)
        todo.extend(refs(schemas[n], set()) - seen)
    return seen


def j(x):
    return json.dumps(x, sort_keys=True, ensure_ascii=False)


def main():
    old = json.loads(show(OLD, "api/openapi.json"))
    new = json.loads(show(NEW, "api/openapi.json"))
    oo, no = ops(old), ops(new)
    print(f"== версии: {OLD} {old['info']['version']} -> {NEW} {new['info']['version']}")
    print(f"== операций: {len(oo)} -> {len(no)}; схем: "
          f"{len(old['components']['schemas'])} -> {len(new['components']['schemas'])}")

    added = sorted(set(no) - set(oo))
    removed = sorted(set(oo) - set(no))
    moved = sorted(k for k in set(oo) & set(no) if oo[k][:2] != no[k][:2])
    print(f"\n== добавлено операций: {len(added)}")
    for k in added:
        print(f"  + {k}: {no[k][0]} {no[k][1]}")
    print(f"== снято операций: {len(removed)}")
    for k in removed:
        print(f"  - {k}: {oo[k][0]} {oo[k][1]}")
    print(f"== сменили путь или метод: {len(moved)}")
    for k in moved:
        print(f"  ~ {k}: {oo[k][0]} {oo[k][1]} -> {no[k][0]} {no[k][1]}")

    dec = declared()
    print(f"\n== объявленные бакендом операции: {len(dec)}")
    touched_schemas = set()
    for k in dec:
        if k not in no:
            print(f"  ! {k}: нет в новом контракте")
            continue
        if k not in oo:
            print(f"  ! {k}: не было в старом контракте")
            continue
        (_, _, a, ap), (_, _, b, bp) = oo[k], no[k]
        parts = []
        for f in ("parameters", "requestBody", "responses", "x-bridge"):
            av, bv = a.get(f), b.get(f)
            if f == "parameters":
                av, bv = (av or []) + ap, (bv or []) + bp
            if j(av) != j(bv):
                if f == "responses":
                    ka, kb = set(a.get(f, {})), set(b.get(f, {}))
                    d = []
                    if kb - ka:
                        d.append("+" + ",".join(sorted(kb - ka)))
                    if ka - kb:
                        d.append("-" + ",".join(sorted(ka - kb)))
                    ch = sorted(x for x in ka & kb if j(a[f][x]) != j(b[f][x]))
                    if ch:
                        d.append("~" + ",".join(ch))
                    parts.append(f"responses[{' '.join(d)}]")
                else:
                    parts.append(f)
        if j(a.get("description")) != j(b.get("description")):
            parts.append("description")
        sa = closure(old, refs(a, set()) | refs(ap, set()))
        sb = closure(new, refs(b, set()) | refs(bp, set()))
        chs = sorted(n for n in sa & sb
                     if j(old["components"]["schemas"][n]) != j(new["components"]["schemas"][n]))
        newref = sorted(sb - sa)
        touched_schemas |= set(chs) | set(newref)
        if parts or chs or newref:
            line = f"  ~ {k}: " + ", ".join(parts) if parts else f"  ~ {k}: определение то же"
            if chs:
                line += f"; схемы изменены: {', '.join(chs)}"
            if newref:
                line += f"; новые схемы в достижимых: {', '.join(newref)}"
            print(line)
        else:
            print(f"  = {k}")

    print(f"\n== изменённые схемы, достижимые из объявленных операций: {len(touched_schemas)}")
    for n in sorted(touched_schemas):
        a = old["components"]["schemas"].get(n)
        b = new["components"]["schemas"][n]
        if a is None:
            print(f"  + {n}")
            continue
        pa, pb = set((a.get("properties") or {})), set((b.get("properties") or {}))
        ra, rb = set(a.get("required", [])), set(b.get("required", []))
        ea, eb = set(a.get("enum", [])), set(b.get("enum", []))
        d = []
        if pb - pa:
            d.append("свойства +" + ",".join(sorted(pb - pa)))
        if pa - pb:
            d.append("свойства -" + ",".join(sorted(pa - pb)))
        if rb - ra:
            d.append("required +" + ",".join(sorted(rb - ra)))
        if ra - rb:
            d.append("required -" + ",".join(sorted(ra - rb)))
        if eb - ea:
            d.append("enum +" + ",".join(sorted(eb - ea)))
        if ea - eb:
            d.append("enum -" + ",".join(sorted(ea - eb)))
        chp = sorted(x for x in pa & pb if j(a["properties"][x]) != j(b["properties"][x]))
        if chp:
            d.append("свойства ~" + ",".join(chp))
        print(f"  ~ {n}: " + ("; ".join(d) if d else "описание или другие ключи"))

    print("\n== служебные операции /test/*")
    for k, (m, p, o, _) in sorted(no.items()):
        if p.startswith("/test/"):
            print(f"  {k}: {m} {p} {sorted(o.get('responses', {}))}")

    print("\n== набор one-domain")
    fo = json.loads(show(OLD, "api/fixtures/one-domain.json"))
    fn = json.loads(show(NEW, "api/fixtures/one-domain.json"))
    for name, f in (("старый", fo), ("новый", fn)):
        units = f.get("units", [])
        kinds = {}
        for u in units:
            kinds[u.get("kind")] = kinds.get(u.get("kind"), 0) + 1
        profs = [p.get("id") for p in f.get("profiles", [])]
        print(f"  {name}: разделы {sorted(f)}; объектов {len(units)}; видов {len(kinds)}; профилей {len(profs)}")
    ko = {u["uid"]: u for u in fo.get("units", [])}
    kn = {u["uid"]: u for u in fn.get("units", [])}
    print(f"  объектов добавлено {len(set(kn) - set(ko))}, снято {len(set(ko) - set(kn))}, "
          f"изменено {sum(1 for u in set(ko) & set(kn) if j(ko[u]) != j(kn[u]))}")
    kk = {}
    for u in set(kn) - set(ko):
        kk[kn[u]["kind"]] = kk.get(kn[u]["kind"], 0) + 1
    if kk:
        print(f"  добавленные по видам: {dict(sorted(kk.items()))}")
    po = {p["id"]: p for p in fo.get("profiles", [])}
    pn = {p["id"]: p for p in fn.get("profiles", [])}
    for pid in sorted(set(po) | set(pn)):
        a, b = po.get(pid), pn.get(pid)
        if a is None:
            print(f"  профиль + {pid} {b.get('version')}")
        elif b is None:
            print(f"  профиль - {pid}")
        else:
            sa, sb = set(a.get("properties") or []), set(b.get("properties") or [])
            if sa != sb or a.get("version") != b.get("version"):
                print(f"  профиль ~ {pid} {a.get('version')} -> {b.get('version')}: "
                      f"+{sorted(sb - sa)} -{sorted(sa - sb)}")
    ref_o, ref_n = fo.get("reference", {}), fn.get("reference", {})
    if j(ref_o) != j(ref_n):
        print(f"  reference изменён: ключи {sorted(ref_n)}")


if __name__ == "__main__":
    main()
