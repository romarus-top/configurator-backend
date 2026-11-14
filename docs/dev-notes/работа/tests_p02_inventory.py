#!/usr/bin/env python3
"""Реестр тестов API consolem, которые касаются видов и карточек (прототип 0.2).

Читает tests/api-*.js consolem (только чтение). Отбирает тесты, в теле или needs которых есть
/kinds, /schema, /creatable, listKinds, getKind, getUnitSchema, getCreatable, testPutKind или
/test/kinds. Для каждого печатает файл:строку, needs, статус в прогоне simulate_caps.p02 и причину.
Затем — сводку: какие операции из needs не входят в срез 0.2 (почему тест SKIP).

Запуск: python3 docs/dev-notes/работа/tests_p02_inventory.py [--consolem ../consolem]
"""
import argparse, os, re, collections
HERE = os.path.dirname(os.path.abspath(__file__))
ap = argparse.ArgumentParser()
ap.add_argument("--consolem", default=os.path.join(HERE, "..", "..", "..", "..", "consolem"))
ap.add_argument("--report", default=os.path.join(HERE, "simulate_caps.p02.out.txt"))
a = ap.parse_args()
root = os.path.abspath(a.consolem); tdir = os.path.join(root, "tests")
SLICE = {"getMe","getReference","stream","listUnits","getUnit","getTreeChildren","getTreePaths",
         "listKinds","getKind","getCreatable","getUnitSchema"}
KEY = re.compile(r"/kinds\b|/schema\b|/creatable\b|listKinds|getKind\b|getUnitSchema|getCreatable|testPutKind|/test/kinds")
TEST_RE = re.compile(r'^\s*test\(\s*"((?:[^"\\]|\\.)*)"')
tests = []
for fn in sorted(os.listdir(tdir)):
    if not (fn.startswith("api-") and fn.endswith(".js")): continue
    L = open(os.path.join(tdir, fn), encoding="utf-8").read().split("\n")
    st = [(i, TEST_RE.match(l).group(1)) for i, l in enumerate(L) if TEST_RE.match(l)]
    for k, (i, n) in enumerate(st):
        e = st[k+1][0] if k+1 < len(st) else len(L)
        tests.append((n, fn, i+1, L[i:e]))
rep = open(a.report, encoding="utf-8").read().split("\n")
status = {}
for l in rep:
    m = re.match(r"^(PASS|FAIL|SKIP)  (.*)$", l)
    if not m: continue
    s, rest = m.groups()
    best = None
    for n, *_ in tests:
        if (rest == n or rest.startswith(n + " — ")) and (best is None or len(n) > len(best)): best = n
    if best: status[best] = (s, rest[len(best):].lstrip(" —"))
hits = [t for t in tests if any(KEY.search(x) for x in t[3])]
print(f"тестов всего: {len(tests)}; касаются видов/схем/creatable: {len(hits)}")
cnt = collections.Counter(); missing = collections.Counter()
for n, fn, ln, body in hits:
    txt = "\n".join(body)
    nm = re.search(r"needs:\s*\[([^\]]*)\]", txt)
    needs = re.findall(r'"([^"]+)"', nm.group(1)) if nm else []
    s, why = status.get(n, ("НЕТ В ОТЧЁТЕ", ""))
    cnt[s] += 1
    miss = [x for x in needs if x not in SLICE and not x.startswith("feature:")]
    for x in miss: missing[x] += 1
    keys = sorted(set(m.group(0) for x in body for m in KEY.finditer(x)))
    print(f"\n{s:5} {fn}:{ln}  {n[:150]}")
    print(f"      needs={needs}  вне среза={miss}  ключи={keys}")
    if why: print(f"      причина: {why[:220]}")
print("\nсводка по статусу:", dict(cnt))
print("операции из needs вне среза 0.2 (сколько тестов):", missing.most_common())
