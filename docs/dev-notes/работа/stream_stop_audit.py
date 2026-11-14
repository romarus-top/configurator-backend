#!/usr/bin/env python3
"""Проверки consolem, которые открывают поток ApiTest.subscribeForTest, и закрывают ли они его в finally.

Запуск из корня репозитория: python3 docs/dev-notes/работа/stream_stop_audit.py [путь к consolem]
"""
import glob
import os
import re
import sys

root = sys.argv[1] if len(sys.argv) > 1 else "../consolem"
total = with_finally = 0
rows = []
for path in sorted(glob.glob(os.path.join(root, "tests", "api-*.js"))):
    text = open(path, encoding="utf-8").read()
    starts = [m.start() for m in re.finditer(r"^\s*test\(", text, re.M)] + [len(text)]
    for begin, end in zip(starts, starts[1:]):
        body = text[begin:end]
        if "subscribeForTest" not in body:
            continue
        total += 1
        line = text.count("\n", 0, begin) + 1
        name = re.search(r'test\("([^"]{0,70})', body)
        guarded = "finally" in body
        with_finally += guarded
        rows.append(f"{os.path.relpath(path, root)}:{line}\t{'finally' if guarded else 'без finally'}\t{name.group(1) if name else '?'}")
print("\n".join(rows))
print(f"проверок с subscribeForTest: {total}; закрывают поток в finally: {with_finally}; без finally: {total - with_finally}")
