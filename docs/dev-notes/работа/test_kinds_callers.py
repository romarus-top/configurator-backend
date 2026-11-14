#!/usr/bin/env python3
"""Кто вызывает служебную операцию PUT /test/kinds/{kind} (testPutKind) в тестах consolem и с какими needs.

В api-units.js обёртка test() сама добавляет needs "kind:<вид плагина>" по тексту теста (PLUGIN_NEEDS,
tests/api-units.js:5-12) — скрипт повторяет это правило. Печатает для каждого теста-вызывателя:
файл:строку, needs (с добавленными) и что помешает выполнить его системе только с видами NGP:
виды плагинов и тестовые виды, cap:domain:delete, assistTurn.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/test_kinds_callers.py > docs/dev-notes/работа/test_kinds_callers.out.txt
"""
import argparse
import os
import re

HERE = os.path.dirname(os.path.abspath(__file__))
ap = argparse.ArgumentParser()
ap.add_argument("--consolem", default=os.path.join(HERE, "..", "..", "..", "..", "consolem"))
root = os.path.abspath(ap.parse_args().consolem)
PLUGIN = [
    (r"CONTROLLER", "kind:security_controller/CONTROLLER"),
    (r"\bSENSOR\b|security_controller\/SENSOR", "kind:security_controller/SENSOR"),
    (r"test\.unknown|\bT\b|\bt[12]\(\)", "kind:test.unknown"),
    (r"test\.perunit|\bPER\b", "kind:test.perunit"),
    (r"w2c\.example\/rows|\bROWS\b", "kind:w2c.example/rows"),
    (r"domain\.shared|\bDOC\b", "kind:domain.shared"),
]
NOT_NGP = re.compile(r"^kind:(security_controller|test\.|w2c\.example|domain\.shared)|^cap:domain:delete$|^assistTurn$")
TEST_RE = re.compile(r'^\s*test\(\s*"((?:[^"\\]|\\.)*)"')
CALL = re.compile(r"/test/kinds|testKindPath\(")
n = runnable = 0
for fn in sorted(os.listdir(os.path.join(root, "tests"))):
    if not (fn.startswith("api-") and fn.endswith(".js")):
        continue
    L = open(os.path.join(root, "tests", fn), encoding="utf-8").read().split("\n")
    st = [(i, TEST_RE.match(l).group(1)) for i, l in enumerate(L) if TEST_RE.match(l)]
    for k, (i, name) in enumerate(st):
        e = st[k + 1][0] if k + 1 < len(st) else len(L)
        body = "\n".join(L[i:e])
        if not CALL.search(body):
            continue
        m = re.search(r"needs:\s*\[([^\]]*)\]", body)
        needs = re.findall(r'"([^"]+)"', m.group(1)) if m else []
        if fn == "api-units.js":
            for rx, need in PLUGIN:
                if re.search(rx, name + body) and need not in needs:
                    needs.append(need)
        blockers = [x for x in needs if NOT_NGP.search(x)]
        n += 1
        runnable += not blockers
        print(f"{fn}:{i + 1}  {name[:90]}")
        print(f"    needs={needs}")
        print(f"    без видов плагинов не выполнится из-за: {blockers or '— (может выполниться)'}")
print(f"\nтестов, вызывающих PUT /test/kinds: {n}; без видов плагинов, тестовых видов, cap:domain:delete и assistTurn: {runnable}")
