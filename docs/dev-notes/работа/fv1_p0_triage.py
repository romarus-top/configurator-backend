#!/usr/bin/env python3
"""П0 этапа ФВ-1 (0.14.0): переходы статусов строк приёмки между прогоном 0.13.4 без фильтра
видимости (ПЗ пина 0df3d9da, 2026-12-16) и прогоном ФВ-1 с фильтром по умолчанию.

Строки сравниваются по имени теста до « — ». Отчёты лежат в tests/acceptance/reports/
(игнорируются git), поэтому вывод сохранён рядом: fv1_p0_triage.out.txt.

Запуск из корня: python3 docs/dev-notes/работа/fv1_p0_triage.py <метка>=<старый>:<новый> ...
"""
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tests" / "acceptance"))
from run import parse_report  # noqa: E402

REPORTS = ROOT / "tests" / "acceptance" / "reports"


def load(name):
    text = (REPORTS / name).read_text(encoding="utf-8")
    summary = [line for line in text.splitlines() if line.startswith("Тесты API:")]
    by_base = {}
    for name, status in parse_report(text).items():
        by_base.setdefault(name.split(" — ")[0], []).append(status)
    by_base = {name: "+".join(sorted(statuses)) for name, statuses in by_base.items()}
    return by_base, (summary[-1] if summary else "нет строки «Тесты API»")


def main(pairs):
    for arg in pairs:
        label, files = arg.split("=", 1)
        old_name, new_name = files.split(":", 1)
        old, old_sum = load(old_name)
        new, new_sum = load(new_name)
        print(f"== {label}: {old_name} -> {new_name}")
        print(f"   было: {old_sum}")
        print(f"   стало: {new_sum}")
        moves = Counter()
        for name in sorted(set(old) | set(new)):
            move = (old.get(name), new.get(name))
            if move[0] == move[1]:
                continue
            moves[move] += 1
            print(f"   {move[0]} -> {move[1]}: {name}")
        print("   переходы: " + (", ".join(f"{a}->{b} {n}" for (a, b), n in sorted(moves.items(), key=str)) or "нет"))


if __name__ == "__main__":
    main(sys.argv[1:])
