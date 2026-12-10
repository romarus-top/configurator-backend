#!/usr/bin/env python3
"""Срез 3.4 по модели: сравнение прогонов simulate_caps по объявлениям тестов.

Прогоны (W/simulate_caps.<имя>.out.txt):
  base — p34-base: 69 операций 3.3, справочник p33_rule_catalog.json (повтор плана 3.3)
  plan — p34-plan: 78 операций (3.3 + 5 расписаний + 4 режима), справочник p34_rule_catalog.json
Имя строки отчёта сопоставляется с объявлением test("…") в ../consolem/tests/api-*.js (как p33_plan_slice.py).
Печатает итоги и все тесты, у которых статус в base и plan различается.
Запуск из корня репозитория: python3 docs/dev-notes/работа/p34_plan_slice.py [base plan]
  base, plan — имена файлов прогонов в W вместо умолчаний; на пине 94a5291a:
  p34_plan_slice.py simulate_caps.p33-plan.94a5291a.out.txt simulate_caps.p34-plan.94a5291a.out.txt
"""
import json
import pathlib
import re
import sys

W = pathlib.Path(__file__).resolve().parent
C = (W / "../../../../consolem").resolve()
RUNS = {"base": "simulate_caps.p34-base.out.txt", "plan": "simulate_caps.p34-plan.out.txt"}
if len(sys.argv) == 3:
    RUNS = {"base": sys.argv[1], "plan": sys.argv[2]}
DECL = re.compile(r'^[ \t]*test\(\s*"((?:[^"\\]|\\.)*)"', re.M)

decls = []
for path in sorted((C / "tests").glob("api-*.js")):
    text = path.read_text(encoding="utf-8")
    for m in DECL.finditer(text):
        decls.append((json.loads('"' + m.group(1) + '"'), f"{path.name}:{text.count(chr(10), 0, m.start()) + 1}"))


def where(name):
    for decl, loc in decls:
        if name == decl or name.startswith(decl + " — "):
            return loc
    return "?"


rows = {}
for key, name in RUNS.items():
    lines = (W / name).read_text(encoding="utf-8").splitlines()
    print(f"{key:5} {name}: {lines[2]}")
    rows[key] = {}
    for line in lines:
        m = re.match(r"(PASS|FAIL|SKIP)  (.+)$", line)
        if m:
            rows[key][re.sub(r"^\[[^]]+\] ", "", m.group(2))] = m.group(1)

changed = sorted((where(n), rows["base"].get(n, "—"), rows["plan"].get(n, "—"), n)
                 for n in set(rows["base"]) | set(rows["plan"]) if rows["base"].get(n) != rows["plan"].get(n))
print(f"\nизменилось строк: {len(changed)}")
for loc, b, p, n in changed:
    print(f"{b:4} -> {p:4}  {loc:26} {n[:150]}")
print("\nFAIL в plan:")
for n, s in sorted(rows["plan"].items()):
    if s == "FAIL":
        print(f"  {where(n):26} {n[:150]}")
