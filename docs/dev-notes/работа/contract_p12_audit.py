#!/usr/bin/env python3
"""Проверяет опорные строки, ссылки и обязательные выводы заметки контракта 1.2."""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "контракт-1.2-групповые-операции.md")
ABBR = {"C": "../consolem", "W": "docs/dev-notes/работа"}

ANCHORS = [
    ("tests/acceptance/manifest.yaml", 2, "consolem: 590e3cc"),
    ("tests/acceptance/manifest.yaml", 8, 'listOperations: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 9, 'createOperation: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 10, 'getOperation: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 11, 'pauseOperation: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 12, 'resumeOperation: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 13, 'cancelOperation: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 14, 'retryFailedOperation: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 15, 'revertOperation: {prototype: "1.2"'),
    ("tests/acceptance/manifest.yaml", 16, 'redoOperation: {prototype: "1.2"'),
    ("C/api/openapi.json", 190, '"operationId": "listOperations"'),
    ("C/api/openapi.json", 195, "Хранятся последние 50"),
    ("C/api/openapi.json", 204, "maximum"),
    ("C/api/openapi.json", 206, "по умолчанию 200"),
    ("C/api/openapi.json", 215, "INVALID_CURSOR"),
    ("C/api/openapi.json", 254, '"operationId": "createOperation"'),
    ("C/api/openapi.json", 259, "expectedVersions"),
    ("C/api/openapi.json", 265, "OperationRequest"),
    ("C/api/openapi.json", 272, "wait"),
    ("C/api/openapi.json", 282, "Принята"),
    ("C/api/openapi.json", 317, '"operationId": "getOperation"'),
    ("C/api/openapi.json", 398, "Устарело"),
    ("C/api/openapi.json", 444, "deprecated"),
    ("C/api/openapi.json", 540, '"operationId": "revertOperation"'),
    ("C/api/openapi.json", 545, "revertOf"),
    ("C/api/openapi.json", 558, "202"),
    ("C/api/openapi.json", 585, '"operationId": "redoOperation"'),
    ("C/api/openapi.json", 590, "stale"),
    ("C/api/openapi.json", 10549, "OperationItemRequest"),
    ("C/api/openapi.json", 10553, '"uid"'),
    ("C/api/openapi.json", 10555, "Ровно одно"),
    ("C/api/openapi.json", 10579, '"folders"'),
    ("C/api/openapi.json", 10585, '"createUnit"'),
    ("C/api/openapi.json", 10597, "OperationRequest"),
    ("C/api/openapi.json", 10601, '"idempotencyKey"'),
    ("C/api/openapi.json", 10608, "minLength"),
    ("C/api/openapi.json", 10609, "10 минут"),
    ("C/api/openapi.json", 10613, "minItems"),
    ("C/api/openapi.json", 10618, '"expectedVersions"'),
    ("C/api/openapi.json", 10622, "pattern"),
    ("C/api/openapi.json", 10627, '"wait"'),
    ("C/api/openapi.json", 10635, "OperationItem"),
    ("C/api/openapi.json", 10639, '"index"'),
    ("C/api/openapi.json", 10640, '"targetId"'),
    ("C/api/openapi.json", 10656, "enum"),
    ("C/api/openapi.json", 10657, '"wait"'),
    ("C/api/openapi.json", 10658, '"run"'),
    ("C/api/openapi.json", 10659, '"ok"'),
    ("C/api/openapi.json", 10660, '"fail"'),
    ("C/api/openapi.json", 10661, '"cancel"'),
    ("C/api/openapi.json", 10664, '"code"'),
    ("C/api/openapi.json", 10673, "Почему шаг"),
    ("C/api/openapi.json", 10679, '"createdId"'),
    ("C/api/openapi.json", 10689, "JSON Pointer"),
    ("C/api/openapi.json", 10705, '"Operation"'),
    ("C/api/openapi.json", 10709, '"id"'),
    ("C/api/openapi.json", 10722, '"revertible"'),
    ("C/api/openapi.json", 10727, '"id"'),
    ("C/api/openapi.json", 10729, "uuid"),
    ("C/api/openapi.json", 10734, "running"),
    ("C/api/openapi.json", 10735, "paused"),
    ("C/api/openapi.json", 10736, "done"),
    ("C/api/openapi.json", 10772, '"ok"'),
    ("C/api/openapi.json", 10775, '"failed"'),
    ("C/api/openapi.json", 10787, '"single"'),
    ("C/api/openapi.json", 10803, '"redoable"'),
    ("C/api/openapi.json", 10897, "NOT_REVERTIBLE"),
    ("C/api/openapi.json", 18148, '"UnitCreate"'),
    ("C/api/openapi.json", 18152, '"kind"'),
    ("C/api/openapi.json", 18153, '"properties"'),
    ("C/api/openapi.json", 18198, '"UnitPatch"'),
    ("C/api/openapi.json", 18201, "JSON Merge Patch"),
    ("C/api/BACKEND.md", 115, "Долгая"),
    ("C/api/BACKEND.md", 116, "SERVER_OFFLINE"),
    ("C/api/BACKEND.md", 117, "Отменить"),
    ("C/api/BACKEND.md", 119, "Идемпотентность"),
    ("C/api/BACKEND.md", 122, "operation.progress"),
    ("C/api/BACKEND.md", 704, "создать объект вида"),
    ("C/api/BACKEND.md", 705, "UnitKind.capabilities"),
    ("C/api/server.js", 75, "UNDO_MS"),
    ("C/api/server.js", 2292, "function undoTop"),
    ("C/api/server.js", 2298, "revertReason"),
    ("C/api/server.js", 2301, "function redoReason"),
    ("C/api/server.js", 2307, "function recordSingle"),
    ("C/api/server.js", 2311, "single: true"),
    ("C/api/server.js", 2332, "total:"),
    ("C/api/server.js", 2338, "index"),
    ("C/api/server.js", 2347, "const pending"),
    ("C/api/server.js", 2352, "holds"),
    ("C/api/server.js", 2357, "function startOperation"),
    ("C/api/server.js", 2359, "redoStack = []"),
    ("C/api/server.js", 4248, '["PATCH", "/units/{uid}"'),
    ("C/api/server.js", 4261, "recordSingle"),
    ("C/api/server.js", 5218, "targets"),
    ("C/api/server.js", 5222, "PRECONDITION_REQUIRED"),
    ("C/api/server.js", 5226, "VERSION_MISMATCH"),
    ("C/api/server.js", 5232, "Только команды"),
    ("C/api/server.js", 5236, "unitStepInstant"),
    ("C/api/server.js", 5248, '["GET", "/operations"'),
    ("C/api/server.js", 5251, "pageList"),
    ("C/api/server.js", 5314, "NOT_REVERTIBLE"),
    ("C/api/server.js", 5323, "revertOf"),
    ("C/api/server.js", 5333, "NOT_REVERTIBLE"),
    ("C/api/server.js", 5341, "redoOf"),
    ("C/api/server.js", 6021, "idempotencyKey"),
    ("C/api/server.js", 6023, "answered.get"),
    ("C/api/server.js", 6043, "answered.set"),
    ("C/tests/api-bulk.js", 12, "Групповое удаление"),
    ("C/tests/api-bulk.js", 28, "deleteObjects"),
    ("C/tests/api-bulk.js", 30, "Групповое удаление"),
    ("C/tests/api-bulk.js", 38, "deleteObjects"),
    ("C/tests/api-bulk.js", 40, "Правка выборки"),
    ("C/tests/api-bulk.js", 50, "[op.ok, op.failed], [6, 0]"),
    ("C/tests/api-bulk.js", 54, "[done.ok, done.failed], [2, 4]"),
    ("C/tests/api-bulk.js", 58, "createOperation"),
    ("C/tests/api-hardware.js", 84, "план карточки"),
    ("C/tests/api-hardware.js", 95, "202"),
    ("C/tests/api-hardware.js", 102, "done"),
    ("C/tests/api-hardware.js", 109, "operation.progress"),
    ("C/tests/api-hardware.js", 112, "версия объекта"),
    ("C/tests/api-hardware.js", 115, "412"),
    ("C/tests/api-hardware.js", 117, "428"),
    ("C/tests/api-hardware.js", 121, "шаг с patch"),
    ("C/tests/api-hardware.js", 129, "/items/1/uid"),
    ("C/tests/api-hardware.js", 131, "items: []"),
    ("C/tests/api-hardware.js", 143, "проверяются до запуска"),
    ("C/tests/api-hardware.js", 157, "операции не было"),
    ("C/tests/api-hardware.js", 160, "Операция с wait"),
    ("C/tests/api-hardware.js", 170, "200"),
    ("C/tests/api-hardware.js", 172, "SERVER_OFFLINE"),
    ("C/tests/api-hardware.js", 182, "202"),
    ("C/tests/api-hardware.js", 186, "idempotencyKey"),
    ("C/tests/api-hardware.js", 192, "b.body.id, a.body.id"),
    ("C/tests/api-hardware.js", 205, "409 BUSY"),
    ("C/tests/api-hardware.js", 208, "409"),
    ("C/tests/api-hardware.js", 211, "другими запросами"),
    ("C/tests/api-hardware.js", 229, "deleteObjects"),
    ("C/tests/api-hardware.js", 231, "папку"),
    ("C/tests/api-hardware.js", 247, "deleteUnit"),
    ("C/tests/api-hardware.js", 249, "частичный успех"),
    ("C/tests/api-hardware.js", 259, "SERVER_OFFLINE"),
    ("C/tests/api-hardware.js", 266, "пауза"),
    ("C/tests/api-hardware.js", 271, "paused"),
    ("C/tests/api-hardware.js", 282, "cancelled"),
    ("C/tests/api-hardware.js", 287, "Повторить неудачные"),
    ("C/tests/api-hardware.js", 295, "retryOf"),
    ("C/tests/api-hardware.js", 301, "Отменить"),
    ("C/tests/api-hardware.js", 310, "revertOf"),
    ("C/tests/api-hardware.js", 318, "reverted"),
    ("C/tests/api-hardware.js", 328, "чужой правки"),
    ("C/tests/api-hardware.js", 335, "VERSION_MISMATCH"),
    ("C/tests/api-hardware.js", 339, "другого поля"),
    ("C/tests/api-hardware.js", 350, "Одиночная правка"),
    ("C/tests/api-hardware.js", 355, "single"),
    ("C/tests/api-hardware.js", 361, "notLast"),
    ("C/tests/api-hardware.js", 373, "isRevert"),
    ("C/tests/api-hardware.js", 376, "Откат по стопке"),
    ("C/tests/api-hardware.js", 389, "reverted"),
    ("C/tests/api-hardware.js", 393, "Откат одиночных"),
    ("C/tests/api-hardware.js", 405, "deleteUnit"),
    ("C/tests/api-hardware.js", 421, "Повтор: после отмены"),
    ("C/tests/api-hardware.js", 424, "stale"),
    ("C/tests/api-hardware.js", 430, "redoOf"),
    ("C/tests/api-hardware.js", 442, "Повтор: цепочка"),
    ("C/tests/api-hardware.js", 449, "notLast"),
    ("C/tests/api-hardware.js", 456, "новая правка очищает"),
    ("C/tests/api-hardware.js", 464, "stale"),
    ("C/tests/api-hardware.js", 467, "Повтор: чужая правка"),
    ("C/tests/api-hardware.js", 474, "VERSION_MISMATCH"),
    ("C/tests/api-hardware.js", 484, "NOT_SUPPORTED"),
    ("C/tests/api-hardware.js", 494, "NOT_SUPPORTED"),
    ("C/tests/api-pages.js", 258, "Папка: состав"),
    ("C/tests/api-pages.js", 267, "ok"),
    ("C/tests/api-pages.js", 275, "folders"),
    ("C/tests/api-pages.js", 283, "selectMax"),
    ("C/tests/harness.js", 174, "/operations/${id}"),
    ("C/tests/harness.js", 179, 'POST", "/operations'),
    ("C/index.html", 4475, "Шаги операции"),
    ("C/index.html", 4481, "patch"),
    ("C/index.html", 4483, "folders"),
    ("C/index.html", 4484, "createUnit"),
    ("C/index.html", 4578, "Запись по uid"),
    ("C/index.html", 4585, "wait:true"),
    ("C/index.html", 4587, "API.get"),
    ("C/index.html", 7451, 'API.post("/operations"'),
    ("C/index.html", 8823, "PATCH /units/{uid}"),
    ("C/index.html", 8839, "API.patch"),
    ("C/index.html", 15883, 'API.post("/operations"'),
    ("C/index.html", 37312, 'API.post("/operations"'),
    ("C/index.html", 37524, "operation.progress"),
    ("C/index.html", 37538, "operation.finished"),
    ("W/simulate_caps.p12.out.txt", 2, "PASS 80, FAIL 81, SKIP 278"),
    ("W/simulate_caps.p12.out.txt", 421, "SKIP  set по разным видам"),
    ("W/simulate_caps.p12.out.txt", 422, "SKIP  шаги операции по uid"),
    ("W/tests_p12_inventory.out.txt", 1, "PASS=44"),
    ("W/tests_p12_inventory.out.txt", 2, "PASS=80"),
    ("W/tests_p12_inventory.out.txt", 4, "CHANGES p11 -> p12: 36"),
    ("W/tests_p12_inventory.out.txt", 42, "SELECTED total=21"),
    ("W/tests_p12_inventory.out.txt", 68, "NEW_PASS_OUTSIDE total=15"),
    ("W/tests_p12_inventory.out.txt", 85, "API_BULK total=3"),
    ("W/tests_p12_inventory.out.txt", 90, "CAPABILITIES operations=9 features=0"),
    ("W/tests_p12_inventory.out.txt", 91, "REQUIRED inherited_1.1=21 new_1.2=21 total=42"),
]

REQUIRED = [
    "21 новая строка",
    "42 обязательные строки",
    "features: []",
    "П-53",
    "П-54",
    "80 `PASS`, 81 `FAIL`, 278 `SKIP`",
    "409 NOT_REVERTIBLE",
    "Данные без источника в NGP",
]


def expand(path):
    if path == "BACKEND.md":
        return "../consolem/api/BACKEND.md"
    if re.fullmatch(r"api-[^/]+\.js", path):
        return "../consolem/tests/" + path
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
