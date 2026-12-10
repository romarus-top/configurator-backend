#!/usr/bin/env python3
"""Оценка отчёта scripts/accept-stand.sh по манифесту для прототипа (target="stand"), без прогона.

Повторяет run.py:evaluate для стенда, как accept_eval_all.py для подделки (ПЗ доводки 0.11.1).
Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/accept_eval_stand.py <отчёт стенда> [прототип]
"""
import sys
from pathlib import Path

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402

report = run.parse_report(Path(sys.argv[1]).read_text(encoding="utf-8"))
proto = sys.argv[2] if len(sys.argv) > 2 else "3.3"
manifest_path = run.ACCEPTANCE_DIR / "manifest.yaml"
manifest = run._load_manifest(manifest_path)
item = manifest["prototypes"][run._prototype_index(manifest, proto)]
baseline = run.parse_report(run._baseline_path(manifest, item, manifest_path).read_text(encoding="utf-8"))
passed_before = []
for before in run._accepted_before(manifest, proto):
    path = run.ACCEPTANCE_DIR / f"passed-{before['id']}.txt"
    passed_before.extend(x for x in path.read_text(encoding="utf-8").splitlines() if x)
errors = run.evaluate(manifest, proto, report, baseline, passed_before, None, target="stand")
print(f"== {proto} (стенд): {'ошибок нет' if not errors else f'ошибок {len(errors)}'}")
for e in errors:
    print(f"   - {e}")
