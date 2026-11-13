#!/usr/bin/env python3
"""Проверка ссылок `путь:строка[-строка]` на ../consolem и notes/ в consolem-контракт.md:
файл существует, строки в пределах файла. Запуск из корня: python3 notes/14-работа/contract_audit_refs.py"""
import re
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
text = (HERE / "consolem-контракт.md").read_text(encoding="utf-8")
ok = bad = 0
for m in re.finditer(r"`(\.\./consolem/[^`:]+|notes/[^`:]+\.md):(\d+)(?:-(\d+))?`", text):
    path, a, b = m.group(1), int(m.group(2)), int(m.group(3) or m.group(2))
    f = (ROOT / path).resolve()
    if not f.exists():
        bad += 1
        print("НЕТ ФАЙЛА", path)
        continue
    n = sum(1 for _ in f.open("rb"))
    if 1 <= a <= b <= n:
        ok += 1
    else:
        bad += 1
        print("ВНЕ ФАЙЛА", path, a, b, "строк", n)
print(f"ссылок проверено {ok + bad}: в порядке {ok}, с ошибкой {bad}")
