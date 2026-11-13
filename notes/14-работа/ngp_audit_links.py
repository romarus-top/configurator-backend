#!/usr/bin/env python3
"""Проверка ссылок `путь:строка` в ngp-подключение.md.

Раскрывает `P/` и `:N` после предыдущего файла, проверяет, что файл есть
и диапазон в пределах файла. С --show печатает первую и последнюю строку диапазона.
Запуск из корня репозитория: python3 notes/14-работа/ngp_audit_links.py [--show]
"""
import pathlib
import re
import sys

HERE = pathlib.Path(__file__).resolve().parent
ROOT = (HERE / "../..").resolve()
DOC = HERE / "ngp-подключение.md"
P = "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl"
RX = re.compile(r"(?P<path>(?:\.\./(?:ngp\.axxon|consolem)|P)/[\w./-]+)?:(?P<a>\d+)(?:-(?P<b>\d+))?")


def main():
    show = "--show" in sys.argv
    total, bad, files_only = 0, [], set()
    cur = None  # последний полный путь: `:N` в следующих ячейках и строках относится к нему
    for ln, text in enumerate(DOC.read_text(encoding="utf-8").split("\n"), 1):
        if text.startswith("```"):
            continue
        for code in re.findall(r"`([^`]+)`", text):
            if re.fullmatch(r"(\.\./(ngp\.axxon|consolem)|P)/[\w./-]+", code):
                files_only.add(code)
            for m in RX.finditer(code):
                # голый `:N` относится к предыдущему пути, только если ячейка с него начинается
                if not m.group("path") and not code.startswith(":"):
                    continue
                path = m.group("path") or cur
                if not path or not (path.startswith("..") or path.startswith("P/")):
                    continue
                cur = path
                full = path.replace("P/", P + "/", 1) if path.startswith("P/") else path
                f = (ROOT / full).resolve()
                a, b = int(m.group("a")), int(m.group("b") or m.group("a"))
                total += 1
                if not f.is_file():
                    bad.append((ln, full, a, b, "нет файла"))
                    continue
                lines = f.read_text(encoding="utf-8", errors="replace").split("\n")
                if b > len(lines) or a < 1 or a > b:
                    bad.append((ln, full, a, b, f"вне файла ({len(lines)} строк)"))
                    continue
                if show:
                    print(f"{ln}: {full}:{a}-{b}\n    {a}: {lines[a-1].strip()[:110]}\n    {b}: {lines[b-1].strip()[:110]}")
    missing_files = [p for p in files_only if not (ROOT / p.replace("P/", P + "/", 1)).exists()]
    print(f"ссылок путь:строка: {total}; ошибок: {len(bad)}; ссылок на файл без строки: {len(files_only)}, отсутствуют: {missing_files}")
    for x in bad:
        print("  ", x)
    return 1 if bad or missing_files else 0


if __name__ == "__main__":
    sys.exit(main())
