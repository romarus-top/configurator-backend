#!/usr/bin/env python3
"""Самопроверка ссылок путь:строка заметки docs/dev-notes/версия-камеры-параметры-драйвера.md.

Ссылка `путь:N` или `путь:N-M`; ссылка `:N` без пути относится к последнему пути в той же строке.
Проверяет: файл есть, строки в пределах файла. Пути — от корня репозитория.
"""
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/версия-камеры-параметры-драйвера.md"
FULL = re.compile(r"`((?:\.\./|\.)?[\w./\-а-яА-ЯёЁ]+\.(?:go|cpp|h|md|py|proto)):(\d+)(?:-(\d+))?`")
SHORT = re.compile(r"`:(\d+)(?:-(\d+))?`")

total = bad = 0
for lineno, line in enumerate(NOTE.read_text(encoding="utf-8").splitlines(), 1):
    refs = []
    last = None
    for m in re.finditer(FULL.pattern + "|" + SHORT.pattern, line):
        if m.group(1):
            last = m.group(1)
            refs.append((last, int(m.group(2)), int(m.group(3) or m.group(2))))
        elif last:
            refs.append((last, int(m.group(4)), int(m.group(5) or m.group(4))))
    for path, start, end in refs:
        total += 1
        file = (ROOT / path).resolve()
        if not file.is_file():
            bad += 1
            print(f"строка {lineno}: нет файла {path}")
            continue
        count = len(file.read_text(encoding="utf-8", errors="replace").splitlines())
        if not (1 <= start <= end <= count):
            bad += 1
            print(f"строка {lineno}: {path}:{start}-{end} вне файла ({count} строк)")
print(f"ссылок: {total}, ошибок: {bad}")
sys.exit(1 if bad else 0)
