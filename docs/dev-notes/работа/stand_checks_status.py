#!/usr/bin/env python3
"""Сводка статусов docs/dev-notes/проверки-на-стенде.md: число строк по статусу и группы «что ждёт».

Только чтение. Статус — первое слово последней ячейки строки таблицы с номером проверки.
Группы «ждёт» взяты из источников, указанных рядом с каждой группой.
"""
import re
import sys
from collections import Counter, defaultdict

PATH = "docs/dev-notes/проверки-на-стенде.md"
STATUSES = ("не проверено", "частично", "подтверждено", "опровергнуто", "неактуально", "проверено")

GROUPS = {
    # docs/dev-notes/стенд-С-исходные.md:195; остановка узла — docs/dev-notes/стенд-супервизор-команды.md:94
    "несколько узлов (Node1, Node2 в домене; отказ — остановка узла супервизором)": [
        "Д11-1", "С-5", "С-6", "С-10", "П1-4", "П1-10", "П-БД-17", "П12-3", "П12-4",
        "П13-17", "П13а-5", "П13а-6", "П13а-7"],
    # docs/dev-notes/журнал-прототипов.md:368
    "видимость по правам и системный аккаунт (К-32)": [
        "П-БД-9", "П-БД-10", "П-БД-11", "П-БД-12", "П-БД-20", "П-БД-21", "П-БД-22", "П-БД-23"],
    # «нужно к» в самой строке
    "будущие этапы": ["Д11-4", "Д11-6"],
}


def main() -> int:
    rows = {}
    for n, line in enumerate(open(PATH, encoding="utf-8"), 1):
        m = re.match(r"\| (\S+?)(?: \([^)]*\))? \|", line)
        if not m or m.group(1) in ("№",) or line.startswith("|---"):
            continue
        last = line.rstrip().rstrip("|").rsplit(" | ", 1)[-1].strip()
        status = next((s for s in STATUSES if last.startswith(s)), "иное")
        if status == "проверено":
            status = "подтверждено"
        rows[m.group(1)] = (n, status)
    counts = Counter(s for _, s in rows.values())
    by = defaultdict(list)
    for k, (_, s) in rows.items():
        by[s].append(k)
    print(f"== строк проверок: {len(rows)}")
    for s in ("подтверждено", "частично", "неактуально", "опровергнуто", "не проверено", "иное"):
        if counts[s]:
            ids = " ".join(by[s]) if s != "не проверено" else "…"
            print(f"  {s}: {counts[s]} — {ids}")
    for name, ids in GROUPS.items():
        missing = [i for i in ids if i not in rows]
        if missing:
            print(f"нет строк {missing}", file=sys.stderr)
            return 1
        open_ids = [i for i in ids if rows[i][1] in ("не проверено", "частично")]
        print(f"== ждёт: {name}: {len(ids)}, открыто {len(open_ids)} — {' '.join(open_ids)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
