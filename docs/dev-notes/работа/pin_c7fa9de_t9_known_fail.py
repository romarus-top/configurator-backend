#!/usr/bin/env python3
"""Т9 доводки 0.11.1: строки known_fail с причиной 204822Z (версия и uid из набора; владелец ответил).

Строка, которая PASS во всех данных отчётах, снимается из known_fail всех прототипов (с --apply):
дальше её держит храповик (passed-<прототип>.txt при принятии). Остальные печатаются — их причину
ищет разбор Т6 (docs/dev-notes/контракт-пин-c7fa9de-fail.md).

Запуск из корня репозитория:
  python3 docs/dev-notes/работа/pin_c7fa9de_t9_known_fail.py [--apply] <отчёт> [<отчёт> ...]
"""
import argparse
import re
import sys
from pathlib import Path

import yaml

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402

MANIFEST = Path("tests/acceptance/manifest.yaml")
MARK = "204822Z"
MARKS = (MARK, "fixture-version")  # одна причина называет запрос без метки времени


def marked(text):
    return any(m in text for m in MARKS)

ap = argparse.ArgumentParser()
ap.add_argument("--apply", action="store_true")
ap.add_argument("reports", nargs="+")
a = ap.parse_args()
reports = [run.parse_report(Path(p).read_text(encoding="utf-8")) for p in a.reports]
manifest = yaml.safe_load(MANIFEST.read_text(encoding="utf-8"))


def statuses(test):
    out = []
    for report in reports:
        found = [s for name, s in report.items() if run._matches_name(name, test)]
        out.append(found[0] if found else "нет")
    return out


tests = {}
for proto in manifest["prototypes"]:
    for item in proto.get("known_fail") or []:
        if isinstance(item, dict) and marked(item.get("reason", "")):
            tests.setdefault(item["test"], []).append(proto["id"])

drop = {t for t in tests if all(s == "PASS" for s in statuses(t))}
for test in sorted(tests):
    mark = "снять" if test in drop else "оставить"
    print(f"{mark:8} {'/'.join(statuses(test)):14} {test}  <- {', '.join(tests[test])}")
print(f"\nстрок с {MARK}: {len(tests)}; PASS во всех {len(reports)} отчётах — {len(drop)}; остаётся {len(tests) - len(drop)}")

if a.apply:
    lines = MANIFEST.read_text(encoding="utf-8").splitlines(keepends=True)
    kept, removed = [], 0
    section = None
    for line in lines:
        m = re.match(r"    (\w+):", line)
        if m:
            section = m.group(1)
        if section == "known_fail" and marked(line) and line.lstrip().startswith("- {test:"):
            item = yaml.safe_load(line.strip()[2:])
            if item["test"] in drop:
                removed += 1
                continue
        kept.append(line)
    MANIFEST.write_text("".join(kept), encoding="utf-8")
    print(f"снято вхождений known_fail: {removed}")
