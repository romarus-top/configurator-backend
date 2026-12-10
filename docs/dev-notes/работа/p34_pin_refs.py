#!/usr/bin/env python3
"""Сверка ссылок ../consolem/<путь>:<строка> документов 3.4 со сменой пина.

Для каждой ссылки берёт строку файла на старом пине и ищет такую же строку
на новом пине (ближайшее совпадение к прежнему номеру). Печатает:
  same   — номер и текст не изменились;
  moved  — текст тот же, номер другой (старый → новый);
  GONE   — такой строки на новом пине нет (надо читать вручную).
Для диапазона a-b проверяет обе границы.

Запуск: python3 docs/dev-notes/работа/p34_pin_refs.py [старый] [новый]
Вывод p34_pin_refs.out.txt снят 2026-12-10 до правки документов: после неё план 3.4
и ADR-032 ссылаются на номера нового пина, и повторный запуск на них неверен.
"""
import re
import subprocess
import sys
from collections import defaultdict

OLD = sys.argv[1] if len(sys.argv) > 1 else "599fce7"
NEW = sys.argv[2] if len(sys.argv) > 2 else "94a5291a"
DOCS = [
    "docs/plans/3.4-расписания.md",
    "docs/dev-notes/контракт-3.4-расписания.md",
    "docs/dev-notes/ngp-ответы-3.4.md",
    "docs/adr/032-schedule-executor-gate-zones/032-schedule-executor-gate-zones.md",
]
REF = re.compile(r"(?:C/|\.\./consolem/)([A-Za-z0-9_./-]+\.[a-z]+):(\d+)(?:-(\d+))?")
# Короткая форма «`:NNN`» после ссылки на файл в той же ячейке не разбираем:
# её печатаем отдельным счётчиком, чтобы проверить вручную.
SHORT = re.compile(r"`:(\d+)(?:-(\d+))?`")

_cache = {}


def lines(rev, path):
    key = (rev, path)
    if key not in _cache:
        r = subprocess.run(["git", "-C", "../consolem", "show", f"{rev}:{path}"],
                           capture_output=True, text=True)
        _cache[key] = r.stdout.split("\n") if r.returncode == 0 else None
    return _cache[key]


def map_line(path, n):
    old, new = lines(OLD, path), lines(NEW, path)
    if old is None or n > len(old):
        return "noold", None
    if new is None:
        return "GONE", None
    text = old[n - 1]
    if n <= len(new) and new[n - 1] == text:
        return "same", n
    cands = [i + 1 for i, t in enumerate(new) if t == text]
    if not cands:
        return "GONE", None
    best = min(cands, key=lambda c: abs(c - n))
    return ("moved" if len(cands) == 1 else f"moved?{len(cands)}"), best


def main():
    stats = defaultdict(int)
    for doc in DOCS:
        with open(doc, encoding="utf-8") as f:
            text = f.read()
        seen = set()
        for m in REF.finditer(text):
            path, a, b = m.group(1), int(m.group(2)), m.group(3)
            key = (path, a, b)
            if key in seen:
                continue
            seen.add(key)
            ra, na = map_line(path, a)
            parts = [f"{ra}:{a}->{na}"]
            st = ra
            if b:
                rb, nb = map_line(path, int(b))
                parts.append(f"{rb}:{b}->{nb}")
                if rb != "same":
                    st = rb if st == "same" else st
            stats[st.split("?")[0]] += 1
            if st != "same":
                print(f"{doc}\t{path}:{a}{'-' + b if b else ''}\t{' '.join(parts)}")
        print(f"# {doc}: ссылок {len(seen)}, коротких `:N` {len(SHORT.findall(text))}")
    print("# итог:", dict(stats))


if __name__ == "__main__":
    main()
