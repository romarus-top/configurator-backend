#!/usr/bin/env python3
"""П0 смены пина consolem 0df3d9da (0.90.0): переходы статусов строк приёмки между прогоном на
старом пине (dcdb7b64, П0 0.85.0) и прогоном на новом (0df3d9da).

Строки сравниваются по имени теста до « — » (хвост строки — подробности прогона). Отчёты лежат
в tests/acceptance/reports/ (игнорируются git), поэтому вывод сохранён рядом:
pin_0df3d9da_p0_triage.out.txt.

Запуск из корня репозитория: python3 docs/dev-notes/работа/pin_0df3d9da_p0_triage.py
"""
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tests" / "acceptance"))
from run import parse_report  # noqa: E402

REPORTS = ROOT / "tests" / "acceptance" / "reports"
PAIRS = [
    ("4", "4-20261216T113345Z.txt", "4-20261216T134004Z.txt"),
    ("4 volume2-bulk", "4-volume2-bulk-20261216T113348Z.txt", "4-volume2-bulk-20261216T134007Z.txt"),
    ("4 volume2-storage", "4-volume2-storage-20261216T113350Z.txt", "4-volume2-storage-20261216T134009Z.txt"),
    ("3.3", "3.3-20261216T114732Z.txt", "3.3-20261216T135344Z.txt"),
    ("3.1", "3.1-20261216T120058Z.txt", "3.1-20261216T140707Z.txt"),
    ("3.1 ownset", "3.1-ownset-20261216T120319Z.txt", "3.1-ownset-20261216T140923Z.txt"),
]


def load(name):
    text = (REPORTS / name).read_text(encoding="utf-8")
    summary = [line for line in text.splitlines() if line.startswith("Тесты API:")]
    # У нескольких тестов одно имя до « — » (например, две строки «Том: шифрование»), поэтому
    # под именем хранится набор статусов всех его строк, а не последний статус.
    by_base = {}
    for name, status in parse_report(text).items():
        by_base.setdefault(name.split(" — ")[0], []).append(status)
    by_base = {name: "+".join(sorted(statuses)) for name, statuses in by_base.items()}
    return by_base, (summary[-1] if summary else "нет строки «Тесты API»")


def count(by_base):
    return dict(Counter(s for statuses in by_base.values() for s in statuses.split("+")))


def main():
    for label, old_name, new_name in PAIRS:
        old, old_sum = load(old_name)
        new, new_sum = load(new_name)
        print(f"== {label}: {old_name} -> {new_name}")
        print(f"   было: {old_sum}")
        print(f"   стало: {new_sum}")
        print(f"   строк: было {count(old)}, стало {count(new)}")
        moves = Counter()
        for name in sorted(set(old) | set(new)):
            move = (old.get(name), new.get(name))
            if move[0] == move[1]:
                continue
            moves[move] += 1
            if move[0] is not None or move[1] != "SKIP":
                print(f"   {move[0]} -> {move[1]}: {name}")
        print("   переходы: " + ", ".join(f"{a}->{b} {n}" for (a, b), n in sorted(moves.items(), key=str)))
        new_names = sorted(n for n in new if n not in old)
        print(f"   новых имён: {len(new_names)}")
        if label == "4":
            for name in new_names:
                print(f"     + [{new[name]}] {name}")


if __name__ == "__main__":
    main()
