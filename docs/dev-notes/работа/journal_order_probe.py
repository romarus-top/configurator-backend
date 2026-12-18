#!/usr/bin/env python3
"""Проба П0-4 смены пина 1207419: порядок записей GET /journal на живом стенде.

Тест «Журнал: новые первыми…» (../consolem/tests/api-read.js:348) сравнивает поле at строками.
Скрипт читает первые 1000 записей так же (страницы по cursor), считает нарушения порядка
строками и по времени и печатает примеры. Запуск: python3 journal_order_probe.py <адрес бакенда> [--all — весь журнал, как env.pages]
"""
import json
import sys
import urllib.request
from datetime import datetime

base = sys.argv[1]
limit_total = 10**9 if "--all" in sys.argv else 1000


def get(path):
    with urllib.request.urlopen(base + path) as r:
        return json.load(r)


items, cursor = [], None
while len(items) < limit_total:
    page = get("/journal?limit=1000" + (f"&cursor={cursor}" if cursor else ""))
    items += page["items"]
    cursor = page.get("nextCursor")
    if not cursor:
        break


def parse(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


ats = [e["at"] for e in items]
by_string = [i for i in range(1, len(ats)) if not ats[i - 1] >= ats[i]]
by_time = [i for i in range(1, len(ats)) if not parse(ats[i - 1]) >= parse(ats[i])]
lengths = sorted({len(a) for a in ats})
print(f"записей {len(ats)}; длины at: {lengths}")
print(f"нарушений порядка строками: {len(by_string)}, по времени: {len(by_time)}")
for i in by_string[:5]:
    print(f"  строками: [{i-1}] {ats[i-1]}  >=  [{i}] {ats[i]} — нет")
for i in by_time[:5]:
    print(f"  по времени: [{i-1}] {ats[i-1]}  >=  [{i}] {ats[i]} — нет")
