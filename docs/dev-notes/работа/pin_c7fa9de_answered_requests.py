#!/usr/bin/env python3
"""Строки манифеста со ссылкой на запросы ngp, отвеченные владельцем к пину c7fa9de, и их статус в отчёте.

Запуск из корня репозитория: python3 docs/dev-notes/работа/pin_c7fa9de_answered_requests.py <отчёт>
Отвеченные запросы — те, у которых в ../consolem на пине есть *-response.md.
"""
import subprocess
import sys
from collections import defaultdict
from pathlib import Path

import yaml

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402

PIN = run._pin_commit(Path("api/PIN"))
names = subprocess.run(["git", "-C", "../consolem", "ls-tree", "--name-only", PIN, "api/requests/"],
                       check=True, capture_output=True, text=True).stdout.split()
answered = sorted(Path(n).name[:-len("-response.md")] for n in names
                  if "Z-ngp-" in n and n.endswith("-response.md"))
ids = {a: a.split("-ngp-")[0] for a in answered}  # 2026-11-15-204822Z
report = run.parse_report(Path(sys.argv[1]).read_text(encoding="utf-8"))
manifest = yaml.safe_load(Path("tests/acceptance/manifest.yaml").read_text(encoding="utf-8"))

hits = defaultdict(dict)  # запрос -> тест -> [(прототип, ключ)]
for proto in manifest["prototypes"]:
    for key in ("known_fail", "stand_known_fail", "allowed_skip"):
        for item in proto.get(key) or []:
            reason = item.get("reason", "") if isinstance(item, dict) else ""
            test = item["test"] if isinstance(item, dict) else item
            for req, rid in ids.items():
                if rid in reason or req.split("-ngp-")[1] in reason:
                    hits[req].setdefault(test, []).append(f"{proto['id']}:{key}")

def status(test):
    found = [s for name, s in report.items() if run._matches_name(name, test)]
    return found[0] if found else "нет в отчёте"

print(f"пин {PIN}; отвеченных запросов ngp: {len(answered)}")
total = 0
for req in answered:
    tests = hits.get(req, {})
    print(f"\n{req}: строк манифеста {len(tests)}")
    for test, where in sorted(tests.items()):
        total += 1
        print(f"  [{status(test)}] {test[:110]}  <- {', '.join(sorted(set(where)))}")
print(f"\nвсего строк со ссылкой на отвеченные запросы: {total}")
