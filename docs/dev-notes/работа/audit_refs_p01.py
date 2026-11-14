#!/usr/bin/env python3
"""Аудит ссылок `путь:строка` заметки docs/dev-notes/контракт-0.1-дерево.md.

Находит ссылки вида `../consolem/<путь>:N[-M]` и продолжения `:N` в той же паре обратных кавычек, проверяет, что файл есть
и строки в его пределах, печатает первую строку диапазона (до 110 символов) для сверки глазами. Ссылки на файлы
этого репозитория (docs/, tests/) проверяются так же. Пишет только в stdout.
"""
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", "..", ".."))
note = os.path.join(ROOT, "docs", "dev-notes", "контракт-0.1-дерево.md")
text = open(note, encoding="utf-8").read()
cache = {}


def lines_of(path):
    if path not in cache:
        full = os.path.normpath(os.path.join(ROOT, path))
        cache[path] = open(full, encoding="utf-8").read().split("\n") if os.path.isfile(full) else None
    return cache[path]


total = bad = 0
for chunk in re.findall(r"`([^`]+)`", text):
    m = re.match(r"((?:\.\./consolem/|docs/|tests/)[^:\s]+):(.+)$", chunk)
    if not m:
        continue
    path, rest = m.groups()
    lines = lines_of(path)
    for part in re.findall(r"(\d+)(?:-(\d+))?", rest):
        a, b = int(part[0]), int(part[1] or part[0])
        total += 1
        if lines is None or b > len(lines) or a < 1 or a > b:
            bad += 1
            print(f"ПЛОХО {path}:{a}-{b} (строк в файле: {None if lines is None else len(lines)})")
            continue
        print(f"ok {path}:{a}{'-' + str(b) if b != a else ''} | {lines[a - 1].strip()[:110]}")
print(f"\nссылок: {total}, вне файла или диапазона: {bad}")
sys.exit(1 if bad else 0)
