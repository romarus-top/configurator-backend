#!/usr/bin/env python3
"""ADR-024: статус строк класса В-67 в отчётах приёмки на поддельном NGP до и после чередователя по сбросу.

Граница — коммит 4127003 (2026-11-24 22:01:23 +0500 = 17:01:23Z): с ним scripts/run2.sh
запускает чередователь с --switch reset (docs/dev-notes/компромиссы.md, К-1, поправка 2026-11-24).
Время отчёта берётся из имени файла (UTC). Отчёты стенда (reports/stand/) не считаются:
там обе строки хранилища в stand_known_fail по другой причине (Р-П0-3).

Запуск из корня репозитория: python3 docs/dev-notes/работа/adr024_reports.py
"""
import pathlib
import re

REPORTS = pathlib.Path("tests/acceptance/reports")
BOUNDARY = "20261124T170123Z"
ROWS = {
    "хранилище": "Хранилище: создать локальное с первым томом",
    "том": "Том только с новым хранилищем",
}
NAME = re.compile(r"^[0-9.а-я]+-(\d{8}T\d{6}Z)\.txt$")


def main() -> None:
    stats = {}  # (период, строка) -> [всего, FAIL]
    for path in sorted(REPORTS.glob("*.txt")):
        m = NAME.match(path.name)
        if not m:
            continue
        period = "после" if m.group(1) >= BOUNDARY else "до"
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
        for key, title in ROWS.items():
            hits = [ln for ln in lines if title in ln]
            if not hits:
                continue
            cell = stats.setdefault((period, key), [0, 0, []])
            cell[0] += 1
            if any(ln.startswith("FAIL") for ln in hits):
                cell[1] += 1
                cell[2].append(path.name)
    for period in ("до", "после"):
        for key in ROWS:
            total, failed, names = stats.get((period, key), [0, 0, []])
            print(f"{period:5} {key:10} отчётов {total:3}  FAIL {failed:3}")
            if period == "после":
                for name in names:
                    print(f"      FAIL в {name}")


if __name__ == "__main__":
    main()
