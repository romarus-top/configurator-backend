#!/usr/bin/env python3
"""Строки consolem, которые касаются расписаний, особых дней, режимов и окон (этап 3.4).

Разбор тестов повторяет contract_p33_inventory.py (функция tests). Печатает
для каждого теста: файл:строка, нужна ли остановка часов (needs clock),
операции 3.4 в needs, прочие needs и имя. В конце — счётчики.
Запуск: python3 docs/dev-notes/работа/contract_p34_inventory.py
"""
import pathlib
import sys
from collections import Counter

import ast
import json
import re
import types

# Модуль contract_p33_inventory исполняет отчёт при импорте, поэтому берём из него
# только константы и функцию tests() — разбор тестов остаётся тем же.
_SRC = pathlib.Path(__file__).resolve().parent / "contract_p33_inventory.py"
_tree = ast.parse(_SRC.read_text(encoding="utf-8"))
_keep = [n for n in _tree.body if isinstance(n, (ast.Import, ast.ImportFrom, ast.FunctionDef))
         and (not isinstance(n, ast.FunctionDef) or n.name == "tests")
         or (isinstance(n, ast.Assign) and any(getattr(t, "id", "") in {"ROOT", "C", "DECL", "SCHEDULE_OPS"} for t in n.targets))]
p33 = types.SimpleNamespace()
_ns = {"__file__": str(_SRC)}
exec(compile(ast.Module(body=_keep, type_ignores=[]), str(_SRC), "exec"), _ns)
p33.tests = _ns["tests"]
C = _ns["C"]
OPS34 = {
    "listSchedules", "createSchedule", "getSchedule", "putSchedule", "deleteSchedule",
    "listDayGroups", "createDayGroup", "getDayGroup", "putDayGroup", "deleteDayGroup",
    "getModes", "putModes", "getModeCurrent", "setModeCurrent",
    "listMaintenanceWindows", "createMaintenanceWindow", "getMaintenanceWindow",
    "putMaintenanceWindow", "deleteMaintenanceWindow",
}


def main():
    rows = []
    for path in sorted((C / "tests").glob("api-*.js")):
        for t in p33.tests(path):
            if not t["schedule"]:
                continue
            ops = sorted(OPS34.intersection(t["needs"]))
            other = [n for n in t["needs"] if n not in OPS34]
            rows.append((t["source"], t["line"], "clock" in t["needs"], ops, other, t["name"], t["fires"]))
    for src, line, clock, ops, other, name, fires in rows:
        print(f"{src}:{line}\tclock={'да' if clock else 'нет'}\tfires={'да' if fires else 'нет'}\t"
              f"ops34={','.join(ops) or '-'}\tneeds={','.join(other) or '-'}\t{name}")
    print()
    print("всего строк:", len(rows))
    print("по файлам:", dict(Counter(r[0] for r in rows)))
    print("needs clock (пропуск при clock=real):", sum(1 for r in rows if r[2]))
    print("журнал запусков (fires):", sum(1 for r in rows if r[6]))
    print("без clock и без fires:", sum(1 for r in rows if not r[2] and not r[6]))


if __name__ == "__main__":
    main()
