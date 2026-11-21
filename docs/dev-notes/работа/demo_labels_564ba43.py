#!/usr/bin/env python3
"""Надписи WebUI из сценариев показа tests/demo/*.md против index.html consolem 590e3cc и 564ba43.

Берёт строки в «ёлочках» из шагов сценариев. Надпись, которая есть в index.html 590e3cc,
но пропала в 564ba43, — кандидат на правку сценария (этап 1.3а). Строки, которых не было
и на 590e3cc, — не надписи интерфейса (имена объектов, пояснения), их скрипт только считает.

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/demo_labels_564ba43.py
"""
import glob
import re
import subprocess

QUOTE = re.compile(r"«([^«»]{2,60})»")


def html(rev):
    return subprocess.run(["git", "-C", "../consolem", "show", f"{rev}:index.html"],
                          capture_output=True, text=True, check=True).stdout


def main():
    old, new = html("590e3cc"), html("564ba43")
    total = lost = other = 0
    for path in sorted(glob.glob("tests/demo/*.md")):
        seen = set()
        for ln, line in enumerate(open(path, encoding="utf-8"), 1):
            for label in QUOTE.findall(line):
                if label in seen:
                    continue
                seen.add(label)
                total += 1
                if label in old and label not in new:
                    lost += 1
                    print(f"- {path}:{ln} «{label}»")
                elif label not in old:
                    other += 1
    print(f"== надписей {total}; пропали в 564ba43: {lost}; не из index.html 590e3cc: {other}")


if __name__ == "__main__":
    main()
