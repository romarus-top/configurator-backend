#!/usr/bin/env python3
"""Т3 пина 5f6ebe4c: сдвиги статусов между базами e14a3f17 и 5f6ebe4c (по имени теста, без хвоста ошибки).
Запуск из корня: python3 docs/dev-notes/работа/pin_5f6ebe4c_rebaseline_diff.py"""
import re
from pathlib import Path
W = Path(__file__).resolve().parent
def load(p):
    d = {}
    for l in p.read_text(encoding="utf-8").splitlines():
        m = re.match(r"(PASS|FAIL|SKIP)\s+(.*)", l)
        if m:
            d[re.split(r" — ", m.group(2))[0]] = m.group(1)
    return d
for old in sorted(W.glob("simulate_caps.*.e14a3f17.out.txt")):
    new = W / old.name.replace("e14a3f17", "5f6ebe4c")
    if not new.exists():
        continue
    a, b = load(old), load(new)
    print(f"== {old.name[14:-17]}")
    for k in sorted(set(a) | set(b)):
        if a.get(k) != b.get(k):
            print(f"  {a.get(k, '—')} -> {b.get(k, '—')}: {k[:130]}")
