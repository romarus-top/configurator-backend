#!/usr/bin/env python3
"""Проверяет опорные строки, ссылки и обязательные выводы заметки контракта 0.4."""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "контракт-0.4-одна-правка.md")
ABBR = {"C": "../consolem", "W": "docs/dev-notes/работа"}

ANCHORS = [
    ("tests/acceptance/manifest.yaml", 2, "consolem: 590e3cc"),
    ("tests/acceptance/manifest.yaml", 154, 'until: "1.1"'),
    ("tests/acceptance/manifest.yaml", 189, 'until: "1.1"'),
    ("tests/acceptance/manifest.yaml", 224, 'until: "1.1"'),
    ("tests/acceptance/manifest.yaml", 262, 'until: "1.1"'),
    ("tests/acceptance/manifest.yaml", 270, "putStreamWatch"),
    ("C/api/openapi.json", 190, '"operationId": "listOperations"'),
    ("C/api/openapi.json", 195, "одиночные правки объектов"),
    ("C/api/openapi.json", 5718, '"operationId": "patchUnit"'),
    ("C/api/openapi.json", 5723, "JSON Merge Patch"),
    ("C/api/openapi.json", 5735, '"name": "If-Match"'),
    ("C/api/openapi.json", 5765, '"ETag"'),
    ("C/api/openapi.json", 10601, '"idempotencyKey"'),
    ("C/api/openapi.json", 10622, '"pattern": "^[!#-~]+$"'),
    ("C/api/openapi.json", 10816, '"PERMISSION_DENIED"'),
    ("C/api/openapi.json", 10817, '"PRECONDITION_REQUIRED"'),
    ("C/api/openapi.json", 10818, '"VERSION_MISMATCH"'),
    ("C/api/openapi.json", 10826, '"SERVER_OFFLINE"'),
    ("C/api/openapi.json", 10828, '"LICENSE_EXCEEDED"'),
    ("C/api/openapi.json", 10829, '"BUSY"'),
    ("C/api/openapi.json", 18071, '"version"'),
    ("C/api/openapi.json", 18198, '"UnitPatch"'),
    ("C/api/openapi.json", 18201, "JSON Merge Patch"),
    ("C/api/BACKEND.md", 105, "Версии и 412"),
    ("C/api/BACKEND.md", 108, "Меняется при любом изменении"),
    ("C/api/BACKEND.md", 109, "Никогда не возвращается"),
    ("C/api/BACKEND.md", 110, "Не меняется без изменений"),
    ("C/api/BACKEND.md", 111, "Пригодна для заголовка"),
    ("C/api/BACKEND.md", 117, "Одиночная правка"),
    ("C/api/BACKEND.md", 119, "Идемпотентность"),
    ("C/api/BACKEND.md", 121, "Шлёт и своё"),
    ("C/api/BACKEND.md", 301, "перечитывания"),
    ("C/api/BACKEND.md", 706, "readOnly"),
    ("C/api/BACKEND.md", 721, "idempotencyKey"),
    ("C/api/server.js", 1179, "newVersion"),
    ("C/api/server.js", 1189, "PRECONDITION_REQUIRED"),
    ("C/api/server.js", 1190, "VERSION_MISMATCH"),
    ("C/api/server.js", 2307, "recordSingle"),
    ("C/api/server.js", 2311, "single: true"),
    ("C/api/server.js", 3143, "PRECONDITION_REQUIRED"),
    ("C/api/server.js", 3144, "current: unitView"),
    ("C/api/server.js", 3240, "applyUnitPatch"),
    ("C/api/server.js", 3285, "entity.changed"),
    ("C/api/server.js", 4248, '["PATCH", "/units/{uid}"'),
    ("C/api/server.js", 4261, "recordSingle"),
    ("C/api/server.js", 5489, "dev.parentId"),
    ("C/api/server.js", 5490, "bump(dev)"),
    ("C/api/server.js", 5515, "версия не растёт"),
    ("C/api/profiles.js", 608, "SERVER_OFFLINE"),
    ("C/api/profiles.js", 798, "LICENSE_EXCEEDED"),
    ("C/api/fixtures/one-domain.json", 2285, '"login"'),
    ("C/api/fixtures/one-domain.json", 2550, '"short"'),
    ("C/tests/api-hardware.js", 25, "Устройство: переименовать"),
    ("C/tests/api-hardware.js", 41, "без If-Match"),
    ("C/tests/api-hardware.js", 53, "пустое имя"),
    ("C/tests/api-hardware.js", 72, "null убирает поле"),
    ("C/tests/api-hardware.js", 350, "Одиночная правка"),
    ("C/tests/api-pages.js", 317, "Поток: stream.hello"),
    ("C/tests/api-pages.js", 349, "PUT не тому экземпляру"),
    ("C/tests/api-read.js", 101, "Неподдержанные вид"),
    ("C/tests/api-read.js", 202, "устройство потеряло"),
    ("C/tests/api-units.js", 401, "readOnly: null"),
    ("C/index.html", 5639, "API.get(`/units/${m.entityId}`)"),
    ("C/index.html", 5700, "объект изменился"),
    ("C/index.html", 5730, "сервер недоступен"),
    ("C/index.html", 7451, 'API.post("/operations"'),
    ("C/index.html", 4585, "wait:true"),
    ("C/index.html", 8839, "API.patch"),
    ("internal/kinds/data/kinds.json", 842, '"kind": "camera"'),
    ("internal/kinds/data/kinds.json", 1189, '"login"'),
    ("internal/kinds/data/kinds.json", 1196, '"readOnly": true'),
    ("internal/kinds/data/kinds.json", 1468, '"short"'),
    ("internal/kinds/data/kinds.json", 1477, '"readOnly": true'),
    ("internal/kinds/source.go", 86, "func Source"),
    ("W/simulate_caps.p03.out.txt", 2, "PASS 27, FAIL 93, SKIP 319"),
    ("W/simulate_caps.p04.out.txt", 2, "PASS 44, FAIL 103, SKIP 292"),
    ("W/simulate_caps.p04-list.out.txt", 2, "PASS 45, FAIL 103, SKIP 291"),
    ("W/simulate_caps.p04-history.out.txt", 2, "PASS 51, FAIL 98, SKIP 290"),
    ("W/simulate_caps.p04-ops.out.txt", 2, "PASS 80, FAIL 81, SKIP 278"),
    ("W/simulate_caps.p04-delete.out.txt", 2, "PASS 52, FAIL 105, SKIP 282"),
    ("W/tests_p04_inventory.out.txt", 8, "CHANGES p03 -> p04: 30"),
    ("W/tests_p04_inventory.out.txt", 235, "PASSED_03 required_lines=20"),
    ("W/tests_p04_inventory.out.txt", 285, "CAMERA_WRITABLE count=19"),
    ("W/tests_p04_inventory.out.txt", 286, "CAMERA_READONLY count=21"),
    ("W/tests_p04_inventory.out.txt", 287, "CAMERA_SECRET count=1"),
    ("notes/13-проверка-документа-11-и-сравнение-с-10.md", 558, "T-01"),
    ("notes/13-проверка-документа-11-и-сравнение-с-10.md", 559, "T-02"),
    ("notes/13-проверка-документа-11-и-сравнение-с-10.md", 560, "T-03"),
    ("notes/13-проверка-документа-11-и-сравнение-с-10.md", 561, "T-04"),
]

REQUIRED = [
    "Итого 28 обязательных строк",
    "FORBIDDEN` в контракте нет",
    "П-41",
    "П-42",
    "Fatal Python error",
    "A→B→A",
    "no-op",
    "0.3 + `patchUnit`",
]


def expand(path):
    if path == "manifest.yaml":
        return "tests/acceptance/manifest.yaml"
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as file:
        return file.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, expected in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = expected in got
        bad += not ok
        suffix = "" if ok else f"  | есть: {got.strip()[:100]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {expected}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:json|js|html|go|md|py|txt|yaml))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if start < 1 or end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(lines)})")
                continue
            suffix = "-" + str(end) if end != start else ""
            print(f"заметка:{number} {last}:{start}{suffix} | {lines[start - 1].strip()[:100]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


def required():
    print("\n== Обязательные выводы ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for phrase in REQUIRED:
        ok = phrase in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {phrase}")
    print(f"Обязательных фраз: {len(REQUIRED)}, расхождений: {bad}")
    return bad


if __name__ == "__main__":
    errors = anchors() + audit() + required()
    print(f"\nИТОГ: расхождений {errors}")
    raise SystemExit(bool(errors))
