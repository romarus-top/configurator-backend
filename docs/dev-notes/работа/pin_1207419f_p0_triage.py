#!/usr/bin/env python3
"""П0 смены пина consolem 1207419 (0.98.0): переходы статусов строк приёмки между прогоном на
старом пине (0df3d9d, ПЗ ФВ-1) и прогоном на новом (1207419).

Строки сравниваются по имени теста до « — » (хвост строки — подробности прогона). Отчёты лежат
в tests/acceptance/reports/ (игнорируются git), поэтому вывод сохранён рядом:
pin_1207419f_p0_triage.out.txt.

Запуск из корня репозитория: python3 docs/dev-notes/работа/pin_1207419f_p0_triage.py
"""
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tests" / "acceptance"))
from run import parse_report  # noqa: E402

REPORTS = ROOT / "tests" / "acceptance" / "reports"
PAIRS = [
    ("4", "4-20261217T183008Z.txt", "4-20261217T211307Z.txt"),
    ("4 volume2-bulk", "4-volume2-bulk-20261217T183010Z.txt", "4-volume2-bulk-20261217T211310Z.txt"),
    ("4 volume2-storage", "4-volume2-storage-20261217T183012Z.txt", "4-volume2-storage-20261217T211312Z.txt"),
    ("3.3", "3.3-20261217T085150Z.txt", "3.3-20261217T212642Z.txt"),
    ("3.1", "3.1-20261217T184355Z.txt", "3.1-20261217T214033Z.txt"),
    ("3.1 ownset", "3.1-ownset-20261217T184617Z.txt", "3.1-ownset-20261217T214259Z.txt"),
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
