#!/usr/bin/env python3
"""Проверка ссылок `путь:строка` плана 0.2 и ADR-006.

Читает только; пишет в stdout. Сокращения документов: C, P, NBL, W.
Для каждой ссылки проверяет, что файл есть и строки (диапазон) в нём существуют.
Файлы, которые создают задачи плана, отмечаются отдельно.
"""
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
DOCS = ["docs/plans/0.2-виды.md", "docs/adr/006-kind-table/006-kind-table.md"]
ABBR = {
    "C/": "../consolem/",
    "P/": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/",
    "NBL/": "../ngp.axxon/BL/NativeBL/",
    "W/": "docs/dev-notes/работа/",
}
REF = re.compile(r"`([^`\s]+?\.[A-Za-z0-9]+):(\d+)(?:-(\d+))?((?:`?,\s*`:\d+(?:-\d+)?)*)`?")
EXTRA = re.compile(r":(\d+)(?:-(\d+))?")


def resolve(path):
    for k, v in ABBR.items():
        if path.startswith(k):
            return v + path[len(k):]
    return path


def main():
    checked, errors, missing = 0, [], set()
    for doc in DOCS:
        text = open(os.path.join(ROOT, doc), encoding="utf-8").read()
        for m in REF.finditer(text):
            path = resolve(m.group(1))
            full = os.path.normpath(os.path.join(ROOT, path))
            spans = [(int(m.group(2)), int(m.group(3) or m.group(2)))]
            for e in EXTRA.finditer(m.group(4) or ""):
                spans.append((int(e.group(1)), int(e.group(2) or e.group(1))))
            if not os.path.exists(full):
                missing.add(path)
                continue
            with open(full, encoding="utf-8", errors="replace") as fh:
                n = sum(1 for _ in fh)
            for a, b in spans:
                checked += 1
                if not (1 <= a <= b <= n):
                    errors.append(f"{doc}: {path}:{a}-{b} — в файле {n} строк")
    for e in errors:
        print("ОШИБКА", e)
    for p in sorted(missing):
        print("нет файла (создаётся задачами плана или опечатка):", p)
    print(f"Ссылок путь:строка проверено: {checked}, ошибок: {len(errors)}, файлов нет: {len(missing)}")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
