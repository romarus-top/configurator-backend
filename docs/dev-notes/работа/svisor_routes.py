#!/usr/bin/env python3
"""Таблица маршрутов HTTP API супервизора (supervisor2) со ссылками путь:строка.

Читает ../supervisor2/svisor/httpapi/routes.go и печатает: строку объявления,
метод, путь (с префиксом /v1), уровень доступа и обработчик. В конце — счёт.
Только читает соседний репозиторий.
"""
import re
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
ROUTES = ROOT.parent / "supervisor2" / "svisor" / "httpapi" / "routes.go"
REL = "../supervisor2/svisor/httpapi/routes.go"


def main() -> int:
    lines = ROUTES.read_text(encoding="utf-8").splitlines()
    rows = []
    i = 0
    while i < len(lines):
        if lines[i].strip() == "Route{" and not lines[i].lstrip().startswith("//"):
            start = i + 1
            body = []
            i += 1
            while not lines[i].strip().startswith("},"):
                body.append(lines[i].strip())
                i += 1
            name, method, path, level, handler = (b.split(" //")[0].strip().rstrip(",") for b in body[:5])
            rows.append((start, method.strip('"'), "/v1" + path.strip('"'), level.replace("auth.", ""), handler))
        i += 1
    for start, method, path, level, handler in rows:
        print(f"{REL}:{start}\t{method}\t{path}\t{level}\t{handler}")
    print(f"== маршрутов: {len(rows)}")
    print("== по методам:", dict(sorted(Counter(r[1] for r in rows).items())))
    print("== по уровням:", dict(sorted(Counter(r[3] for r in rows).items())))
    return 0


if __name__ == "__main__":
    sys.exit(main())
