#!/usr/bin/env python3
"""Раскладка уникальных ошибок П0 по причинам (вывод p0_stand_triage.py).

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/p0_stand_triage.py <отчёт> .run/summary.json > .run/p0-triage.txt
  python3 docs/dev-notes/работа/p0_classify.py .run/p0-triage.txt <отчёт стенда>
Причину берёт из строки FAIL отчёта: в выводе разбора ключ «хуже эталона» обрезан до 160 знаков.
"""
import re
import sys
from collections import defaultdict

CLASSES = [
    ("сброс 503 (ChangeConfig завис)", r"reset → 503"),
    ("сброс 422 (fixturePatch)", r"reset → 422"),
    ("TypeError в наборе", r"TypeError"),
    ("служебная операция стенда", r"служебная операция"),
]

lines = open(sys.argv[1], encoding="utf-8").read().splitlines()
start = next(i for i, l in enumerate(lines) if l.startswith("== уникальных"))
items, cur = [], None
for l in lines[start + 1:]:
    if l.startswith("- с "):
        m = re.match(r"- с (\S+): (.*)", l)
        cur = [m.group(1), m.group(2), ""]
        items.append(cur)
    elif l.strip().startswith("причина:") and cur:
        cur[2] = l.strip()[len("причина:"):].strip()
    elif l.startswith("=="):
        break
report = [l for l in open(sys.argv[2], encoding="utf-8").read().splitlines() if l.startswith("FAIL")]
for it in items:
    name = re.sub(r"^(хуже эталона|обязательный или принятый раньше тест) ?'?:? ?", "", it[1])[:60]
    hit = next((l for l in report if name and name in l), "")
    it[2] = it[2] + " " + hit
groups = defaultdict(list)
for proto, name, why in items:
    cls = next((c for c, rx in CLASSES if re.search(rx, name + " " + why)), "прочее")
    groups[cls].append((proto, name, why))
print(f"уникальных ошибок: {len(items)}")
for cls, rows in sorted(groups.items(), key=lambda kv: -len(kv[1])):
    print(f"\n== {cls}: {len(rows)}")
    for proto, name, why in rows:
        tail = "" if cls != "прочее" else f" | {why[:160]}"
        print(f"  с {proto}: {name[:110]}{tail}")
