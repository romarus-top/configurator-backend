#!/usr/bin/env python3
"""Пересчёт среза 3.3 после П-33-2/П-33-3: сравнение прогонов simulate_caps по объявлениям тестов.

Прогоны (все — W/simulate_caps.<имя>.out.txt):
  base    — p32-caps.599fce7: принятый 3.2, 61 операция
  s5      — p33-s5: срез S5 контракта, 73 операции, полный справочник набора
  fullcat — p33-plan-fullcat: 69 операций плана 3.3, справочник набора, ruleFeatures=whenAny
  plan    — p33-plan: 69 операций плана 3.3, --rule-catalog p33_rule_catalog.json
Имя строки отчёта сопоставляется с объявлением test("…") в ../consolem/tests/api-*.js так же,
как contract_p33_inventory.py: точное имя или имя + « — …».
Печатает итоги и все тесты, у которых статус в base, fullcat и plan различается.
Запуск из корня репозитория: python3 docs/dev-notes/работа/p33_plan_slice.py
"""
import json
import pathlib
import re

W = pathlib.Path(__file__).resolve().parent
C = (W / "../../../../consolem").resolve()
RUNS = {
    "base": "simulate_caps.p32-caps.599fce7.out.txt",
    "s5": "simulate_caps.p33-s5.out.txt",
    "fullcat": "simulate_caps.p33-plan-fullcat.out.txt",
    "plan": "simulate_caps.p33-plan.out.txt",
}
DECL = re.compile(r'^[ \t]*test\(\s*"((?:[^"\\]|\\.)*)"', re.M)

decls = []
for path in sorted((C / "tests").glob("api-*.js")):
    text = path.read_text(encoding="utf-8")
    for m in DECL.finditer(text):
        decls.append((json.loads('"' + m.group(1) + '"'), f"{path.name}:{text.count(chr(10), 0, m.start()) + 1}"))

rows = {}
for key, name in RUNS.items():
    lines = (W / name).read_text(encoding="utf-8").splitlines()
    print(f"{key:8} {name}: {lines[2]}")
    rows[key] = [(m.group(1), re.sub(r"^\[[^]]+\] ", "", m.group(2))) for m in (re.match(r"(PASS|FAIL|SKIP)  (.+)$", l) for l in lines) if m]


def status(key, name):
    found = [s for s, text in rows[key] if text == name or text.startswith(name + " — ")]
    return found[0] if len(found) == 1 else ("-" if not found else "AMB")


print("\nтест | base | s5 | fullcat | plan")
n = 0
counts = {}
for name, where in decls:
    st = {k: status(k, name) for k in RUNS}
    if len({st["base"], st["fullcat"], st["plan"]}) > 1:
        n += 1
        print(f"{where} | {st['base']} | {st['s5']} | {st['fullcat']} | {st['plan']} | {name[:110]}")
        tr = f"{st['base']}->{st['plan']}"
        counts[tr] = counts.get(tr, 0) + 1
print(f"\nразличий: {n}; переходы base→plan: {counts}")
