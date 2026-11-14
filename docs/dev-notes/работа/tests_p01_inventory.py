#!/usr/bin/env python3
"""Реестр тестов API consolem для прототипа 0.1 «Дерево».

Читает tests/api-*.js consolem (только чтение), находит объявления test("имя", fn, {needs}),
сопоставляет их со строками отчёта эталонного прогона simulate_caps.p01.out.txt и печатает:
- сводку PASS/FAIL/SKIP по прогону;
- для каждой строки PASS — файл:строку, needs, пути запросов в теле теста и обращения к FX.;
- строки FAIL без «нет в capabilities» (провал не из-за среза операций).

Запуск: python3 docs/dev-notes/работа/tests_p01_inventory.py [--consolem ../consolem]
"""
import argparse
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ap = argparse.ArgumentParser()
ap.add_argument("--consolem", default=os.path.join(HERE, "..", "..", "..", "..", "consolem"))
ap.add_argument("--report", default=os.path.join(HERE, "simulate_caps.p01.out.txt"))
args = ap.parse_args()
root = os.path.abspath(args.consolem)
tdir = os.path.join(root, "tests")

TEST_RE = re.compile(r'^\s*test\(\s*"((?:[^"\\]|\\.)*)"')
tests = []  # (name, file, line, body_lines)
for fn in sorted(os.listdir(tdir)):
    if not (fn.startswith("api-") and fn.endswith(".js")):
        continue
    lines = open(os.path.join(tdir, fn), encoding="utf-8").read().split("\n")
    starts = [(i, TEST_RE.match(l).group(1)) for i, l in enumerate(lines) if TEST_RE.match(l)]
    for k, (i, name) in enumerate(starts):
        end = starts[k + 1][0] if k + 1 < len(starts) else len(lines)
        tests.append((name, fn, i + 1, end, lines[i:end]))

print(f"consolem: {root}")
print(f"тестов API (объявлений test(\"…\")): {len(tests)}")

report = open(args.report, encoding="utf-8").read().split("\n")
status = {}
for l in report:
    m = re.match(r"^(PASS|FAIL|SKIP)  (.*)$", l)
    if not m:
        continue
    st, rest = m.groups()
    # имя теста — самый длинный префикс, совпадающий с объявленным именем
    for name, *_ in tests:
        if rest == name or rest.startswith(name + " — "):
            status[name] = (st, rest[len(name):].lstrip(" —"))
            break
    else:
        status.setdefault("@" + rest[:80], (st, ""))

cnt = {}
for st, _ in status.values():
    cnt[st] = cnt.get(st, 0) + 1
print("строк отчёта по статусам:", cnt)
unmatched = [k for k in status if k.startswith("@")]
print(f"строк отчёта без объявления test() (сквозные строки стенда): {len(unmatched)}")
for k in unmatched:
    print("   ", status[k][0], k[1:])

PATH_RE = re.compile(r'[`"](/(?:units|tree|kinds|me|reference|stream|objects|folders|rules|journal|access|test|operations|exports|settings)[^`"]*)[`"]')
NEEDS_RE = re.compile(r"needs:\s*\[([^\]]*)\]")
FX_RE = re.compile(r"FX\.(\w+)")
PROP_RE = re.compile(r"properties\.(\w+)|properties\[\"(\w+)\"\]")
STAT_RE = re.compile(r"(status\.\w+(?:\.\w+)*|stateSummary\.?\w*|parentCount|hasChildren|subtype|folders|serverId|total|nextCursor|idsMax|ETag|etag)")

def describe(t):
    name, fn, line, end, body = t
    text = "\n".join(body)
    needs = NEEDS_RE.findall(text)
    paths = sorted(set(p.split("?")[0].split("${")[0] for p in PATH_RE.findall(text)))
    qs = sorted(set(re.findall(r"[?&](\w+)=", text)))
    fx = sorted(set(FX_RE.findall(text)))
    props = sorted(set(a or b for a, b in PROP_RE.findall(text)))
    fields = sorted(set(STAT_RE.findall(text)))
    return needs, paths, qs, fx, props, fields

print("\n== PASS (кандидаты в обязательные 0.1) ==")
n = 0
for t in tests:
    st = status.get(t[0])
    if not st or st[0] != "PASS":
        continue
    n += 1
    needs, paths, qs, fx, props, fields = describe(t)
    print(f"\n[{n}] {t[0]}")
    print(f"    место: tests/{t[1]}:{t[2]}-{t[3]}")
    print(f"    needs: {needs or '—'}")
    print(f"    пути: {paths}")
    print(f"    параметры запроса: {qs}")
    print(f"    FX.: {fx}")
    print(f"    properties.: {props}")
    print(f"    поля: {fields}")
    if st[1]:
        print(f"    итог в отчёте: {st[1][:160]}")

print("\n== FAIL не из-за среза операций (нет «нет в capabilities») ==")
for t in tests:
    st = status.get(t[0])
    if st and st[0] == "FAIL" and "нет в capabilit" not in st[1]:
        print(f"  tests/{t[1]}:{t[2]}  {t[0]} — {st[1][:200]}")
for k in unmatched:
    if status[k][0] == "FAIL":
        print(f"  (стенд) {k[1:]} — {status[k][1][:160]}")

print("\n== FAIL из-за среза: операция, которой нет в 0.1 ==")
ops = {}
for t in tests:
    st = status.get(t[0])
    if st and st[0] == "FAIL" and "нет в capabilit" in st[1]:
        m = re.search(r"(\w+) нет в capabilit", st[1])
        ops.setdefault(m.group(1) if m else "?", []).append(f"tests/{t[1]}:{t[2]}")
for op, where in sorted(ops.items(), key=lambda x: -len(x[1])):
    print(f"  {op}: {len(where)} — {', '.join(where[:6])}{' …' if len(where) > 6 else ''}")
print("  всего:", sum(len(v) for v in ops.values()))
