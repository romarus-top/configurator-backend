#!/usr/bin/env python3
"""Проверка ссылок `путь:строка` в w2c-образец.md: файл есть, строка в пределах файла; печатает начало строки.

  python3 notes/14-работа/audit_links.py [--show]
"""
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
DOC = HERE / "w2c-образец.md"

refs = re.findall(r"`((?:\.\./|notes/)[^`\s]+?):(\d+)`", DOC.read_text(encoding="utf-8"))
uniq = sorted(set(refs))
bad = 0
for path, line in uniq:
    p = (ROOT / path).resolve()
    n = int(line)
    if not p.is_file():
        print("NO FILE", path); bad += 1; continue
    lines = p.read_text(encoding="utf-8", errors="replace").splitlines()
    if not 1 <= n <= len(lines):
        print("NO LINE", f"{path}:{n}", "of", len(lines)); bad += 1; continue
    if "--show" in sys.argv:
        print(f"{path}:{n}: {lines[n-1].strip()[:110]}")
print(f"refs total: {len(refs)}, unique: {len(uniq)}, broken: {bad}")
