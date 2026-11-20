#!/usr/bin/env python3
"""Сравнение отчётов тестов API consolem: принятый прогон 1.3 (590e3cc) и пробный (564ba43).

Строки отчёта 564ba43 несут слой: `PASS  [механизм] имя`. Скрипт снимает префикс `[…] `
и сравнивает по имени (как tests/acceptance/run.py:_matches_name — имя или «имя — …»).
Печатает переходы статусов, итог по обязательным строкам манифеста прототипа 1.3 и
причины новых FAIL, сгруппированные по началу текста отказа.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/consolem_564ba43_compare.py <старый отчёт> <новый отчёт>
"""
import collections
import re
import sys

LAYER = re.compile(r"^\[[^\]]+\] ")


def parse(path):
    rep = {}
    for line in open(path, encoding="utf-8"):
        line = line.rstrip("\n")
        for st in ("PASS", "FAIL", "SKIP"):
            if line.startswith(st + "  "):
                rest = LAYER.sub("", line[len(st) + 2:])
                rep[rest] = st
    return rep


def status(rep, name):
    if name in rep:
        return rep[name], name
    for k, v in rep.items():
        if k.startswith(name + " — "):
            return v, k
    return None, None


def manifest_section(proto, key):
    out, cur, sect = [], None, None
    for line in open("tests/acceptance/manifest.yaml", encoding="utf-8"):
        m = re.match(r'\s{2}- id: "([^"]+)"', line)
        if m:
            cur, sect = m.group(1), None
            continue
        m = re.match(r"\s{4}(\w+):", line)
        if m:
            sect = m.group(1)
            continue
        if cur == proto and sect == key:
            m = re.match(r'\s+- (?:\{test: )?"((?:\\.|[^"])*)"', line)
            if m:
                out.append(m.group(1).replace('\\"', '"'))
    return out


def short(name):
    return name.split(" — ")[0]


def main():
    old, new = parse(sys.argv[1]), parse(sys.argv[2])
    on = {short(k): v for k, v in old.items()}
    nn = {short(k): v for k, v in new.items()}
    keys = sorted(set(on) | set(nn))
    trans = collections.Counter((on.get(k, "—"), nn.get(k, "—")) for k in keys)
    print("== переходы статусов по имени теста (до « — »): старый -> новый: число")
    for (a, b), c in sorted(trans.items()):
        print(f"  {a:4} -> {b:4}: {c}")
    print("\n== были PASS, стали не PASS")
    for k in keys:
        if on.get(k) == "PASS" and nn.get(k) != "PASS":
            full = next((x for x in new if short(x) == k), k)
            print(f"  {on.get(k)} -> {nn.get(k, '—')}: {full[:300]}")
    print("\n== обязательные строки манифеста 1.3 (required)")
    req = manifest_section("1.3", "required")
    bad = []
    for n in req:
        st, _ = status(new, n)
        if st != "PASS":
            bad.append((n, st))
    print(f"  всего {len(req)}, не PASS в новом прогоне: {len(bad)}")
    for n, st in bad:
        _, full = status(new, n)
        print(f"  - {st or 'нет строки'}: {(full or n)[:300]}")
    print("\n== новые FAIL (не FAIL в старом), по причине")
    groups = collections.defaultdict(list)
    for k, v in new.items():
        if v == "FAIL" and on.get(short(k)) != "FAIL":
            reason = k.split(" — ", 1)[1] if " — " in k else "?"
            groups[reason[:90]].append(short(k))
    for r, ns in sorted(groups.items(), key=lambda x: -len(x[1])):
        print(f"  [{len(ns)}] {r}")
        for n in ns[:4]:
            print(f"      {n[:150]}")


if __name__ == "__main__":
    main()
