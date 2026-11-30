#!/usr/bin/env python3
"""Число находок в docs/dev-notes/стенд-проверки-находки.md: строки таблиц с номером находки,
разделы (волны и разборы) и пометки в столбце «Раскладка» (строка может нести несколько пометок).
Только чтение."""
import collections
import re

PATH = "docs/dev-notes/стенд-проверки-находки.md"
MARKS = ("для сведения", "расхождение поддельного", "баг бакенда", "исправлено", "вопрос владельцу",
         "подтверждено", "дефект ngp", "ошибка ngp", "ошибка заметки")

rows, sections = [], 0
for line in open(PATH, encoding="utf-8"):
    if line.startswith("## "):
        sections += 1
    if re.match(r"\| [А-ЯA-Z][А-Яа-яA-Z0-9]*-\d", line):
        rows.append([c.strip() for c in line.split("|")])
marks = collections.Counter()
for cells in rows:
    layout = cells[3].lower()
    for m in MARKS:
        if m in layout:
            marks[m] += 1
print(f"разделов: {sections}, строк находок: {len(rows)}")
for m in MARKS:
    print(f"  «{m}»: {marks[m]}")
