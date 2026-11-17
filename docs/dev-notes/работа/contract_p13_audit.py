#!/usr/bin/env python3
"""Проверяет опорные строки, ссылки и обязательные выводы заметки контракта 1.3."""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "контракт-1.3-создание-удаление.md")
ABBR = {"C": "../consolem", "W": "docs/dev-notes/работа"}
ANCHORS = [
    ("tests/acceptance/manifest.yaml", 2, "consolem: 590e3cc"),
    ("tests/acceptance/manifest.yaml", 63, 'deleteObjects: {prototype: "1.3"'),
    ("tests/acceptance/manifest.yaml", 98, 'runKindAction: {prototype: "1.3"'),
    ("tests/acceptance/manifest.yaml", 100, 'createUnits: {prototype: "1.3"'),
    ("tests/acceptance/manifest.yaml", 103, 'deleteUnit: {prototype: "1.3"'),
    ("tests/acceptance/manifest.yaml", 104, 'moveUnit: {prototype: "1.3"'),
    ("tests/acceptance/manifest.yaml", 105, 'runUnitAction: {prototype: "1.3"'),
    ("tests/acceptance/manifest.yaml", 131, 'getCreatable: {prototype: "1.3"'),
    ("tests/acceptance/manifest.yaml", 133, 'validateUnits: {prototype: "1.3"'),
    ("C/api/openapi.json", 3365, '"operationId": "deleteObjects"'),
    ("C/api/openapi.json", 5362, '"operationId": "runKindAction"'),
    ("C/api/openapi.json", 5633, '"operationId": "createUnits"'),
    ("C/api/openapi.json", 5638, "частичный успех"),
    ("C/api/openapi.json", 5794, '"operationId": "deleteUnit"'),
    ("C/api/openapi.json", 5859, '"operationId": "moveUnit"'),
    ("C/api/openapi.json", 5937, '"operationId": "runUnitAction"'),
    ("C/api/openapi.json", 7509, '"operationId": "getCreatable"'),
    ("C/api/openapi.json", 7600, '"operationId": "validateUnits"'),
    ("C/api/openapi.json", 10918, '"ObjectsDeleteRequest"'),
    ("C/api/openapi.json", 10925, "selectMax"),
    ("C/api/openapi.json", 10956, '"ObjectsDeleteResult"'),
    ("C/api/openapi.json", 18148, '"UnitCreate"'),
    ("C/api/openapi.json", 18189, '"children"'),
    ("C/api/openapi.json", 18194, "createParents"),
    ("C/api/openapi.json", 18220, '"UnitsCreateRequest"'),
    ("C/api/openapi.json", 18240, '"UnitsCreateResult"'),
    ("C/api/openapi.json", 18271, '"failed"'),
    ("C/api/openapi.json", 18307, '"Creatable"'),
    ("C/api/openapi.json", 18348, '"UnitActionRequest"'),
    ("C/api/openapi.json", 18381, '"UnitMoveRequest"'),
    ("C/api/openapi.json", 18402, '"UnitsValidateRequest"'),
    ("C/api/openapi.json", 18444, '"UnitsValidateResult"'),
    ("C/api/BACKEND.md", 115, "Долгая"),
    ("C/api/BACKEND.md", 117, "Удаление, папки, пароль"),
    ("C/api/BACKEND.md", 119, "10 минут"),
    ("C/api/BACKEND.md", 125, "Удаление и отмена"),
    ("C/api/BACKEND.md", 128, "recordMode: none"),
    ("C/api/BACKEND.md", 171, "DISK_TAKEN"),
    ("C/api/BACKEND.md", 172, "resOptions"),
    ("C/api/BACKEND.md", 705, "UnitKind.capabilities"),
    ("C/api/server.js", 3049, "Что можно создать"),
    ("C/api/server.js", 3315, "родителем"),
    ("C/api/server.js", 3320, "withParent"),
    ("C/api/server.js", 3322, "capOf"),
    ("C/api/server.js", 3349, "spec.children"),
    ("C/api/server.js", 3391, "Удалить объект с потомками"),
    ("C/api/server.js", 3487, "unitRestore"),
    ("C/api/server.js", 3512, 'capOf(u.kind, "delete")'),
    ("C/api/server.js", 3537, "PARENT_MISMATCH"),
    ("C/api/profiles.js", 830, "SOURCE_GONE"),
    ("C/api/profiles.js", 850, "recordState"),
    ("C/tests/api-devices.js", 34, "Добавить: камера"),
    ("C/tests/api-devices.js", 39, "String(max + 1)"),
    ("C/tests/api-devices.js", 46, "частичный успех"),
    ("C/tests/api-devices.js", 60, "res.failed"),
    ("C/tests/api-devices.js", 63, "повтор с тем же ключом"),
    ("C/tests/api-devices.js", 74, "assert.eq(b, a"),
    ("C/tests/api-devices.js", 80, "Добавить из найденного"),
    ("C/tests/api-devices.js", 90, "Определить модель"),
    ("C/tests/api-devices.js", 103, "Удалить устройство"),
    ("C/tests/api-devices.js", 119, "recordDetectorIds"),
    ("C/tests/api-devices.js", 121, 'k === "det"'),
    ("C/tests/api-devices.js", 157, "Поиск в сети"),
    ("C/tests/api-devices.js", 229, "ipsrv:"),
    ("C/tests/api-devices.js", 240, "parentId, null"),
    ("C/tests/api-devices.js", 299, "Потоки:"),
    ("C/tests/api-devices.js", 320, "основной остаётся"),
    ("C/tests/api-devices.js", 327, "resOptions"),
    ("C/tests/api-devices.js", 403, "detectorOptions"),
    ("C/tests/api-devices.js", 548, "Поддетектор"),
    ("C/tests/api-devices.js", 638, "Удаление детектора"),
    ("C/tests/api-devices.js", 647, "поддетектор вернулся"),
    ("C/tests/api-devices.js", 940, "Профиль при добавлении"),
    ("C/tests/api-devices.js", 1077, "Метки, тревожные виды"),
    ("C/tests/api-storage.js", 7, "Свободный диск"),
    ("C/tests/api-storage.js", 34, "создать локальное"),
    ("C/tests/api-storage.js", 37, "usedPercent"),
    ("C/tests/api-storage.js", 61, "createParents пуст"),
    ("C/tests/api-storage.js", 68, "NOT_SUPPORTED"),
    ("C/tests/api-storage.js", 73, "DISK_TAKEN"),
    ("C/tests/api-storage.js", 84, "одной строкой"),
    ("C/tests/api-storage.js", 89, "/children/1/properties/disk"),
    ("C/tests/api-storage.js", 95, "пароль NAS"),
    ("C/tests/api-storage.js", 110, "команда format"),
    ("C/tests/api-storage.js", 126, "env.finished"),
    ("C/tests/api-storage.js", 135, "cap:volume:delete"),
    ("C/tests/api-storage.js", 137, "камеры остаются"),
    ("C/tests/api-storage.js", 146, "следующее стало основным"),
    ("C/tests/api-storage.js", 153, "команда check"),
    ("C/tests/api-storage.js", 164, "у локального проверки нет"),
    ("C/tests/api-storage.js", 180, "onDelete: keep"),
    ("C/tests/api-storage.js", 193, "recordState"),
    ("C/tests/api-storage.js", 195, "NOT_SUPPORTED"),
    ("C/tests/api-storage.js", 213, "archive.network"),
    ("C/tests/api-storage.js", 228, "во время format"),
    ("C/tests/api-storage.js", 248, "format шагом"),
    ("C/tests/api-storage.js", 266, "Откат: правка хранилища"),
    ("C/tests/api-storage.js", 282, "адрес и размер"),
    ("C/tests/api-storage.js", 303, "созданное хранилище"),
    ("C/tests/api-storage.js", 328, "форматирование в стопку"),
    ("C/tests/api-units.js", 189, "creatable"),
    ("C/tests/api-units.js", 327, "создать test.unknown"),
    ("C/tests/api-units.js", 342, "секрета в ответе нет"),
    ("C/tests/api-units.js", 473, "move:"),
    ("C/tests/api-units.js", 564, "шаги операции"),
    ("C/tests/api-units.js", 593, "validate не пишет"),
    ("C/tests/api-units.js", 615, "VALIDATION_FAILED"),
    ("C/tests/api-units.js", 619, "DELETE с детьми"),
    ("C/tests/api-units.js", 634, "удаление откачено"),
    ("C/tests/api-units.js", 650, "/objects/delete"),
    ("C/tests/api-units.js", 659, "оба удаления откачены"),
    ("C/tests/api-units.js", 783, "запись ядром"),
    ("C/tests/api-units.js", 801, "откат POST /units"),
    ("C/tests/api-units.js", 816, "обязательным секретом"),
    ("C/tests/api-units.js", 833, "потомок занят"),
    ("C/tests/api-units.js", 891, "Команда вида без объекта"),
    ("C/tests/api-bulk.js", 12, "Групповое удаление"),
    ("C/tests/api-bulk.js", 23, "VERSION_MISMATCH"),
    ("C/tests/api-bulk.js", 30, "хранилище"),
    ("C/tests/api-hardware.js", 211, "в групповом удалении"),
    ("C/tests/api-hardware.js", 222, "failed"),
    ("C/tests/api-hardware.js", 231, "папку"),
    ("C/tests/api-hardware.js", 393, "Откат одиночных"),
    ("C/tests/api-hardware.js", 404, "удаление не возвращается"),
    ("C/tests/api-hardware.js", 511, "defaults и readConfig"),
    ("C/tests/api-domains.js", 40, "Домен: переименовать"),
    ("C/tests/api-domains.js", 88, "принять в домен"),
    ("C/tests/api-domains.js", 103, "групповой перенос"),
    ("C/tests/api-domains.js", 119, "повтор операции"),
    ("C/tests/api-domains.js", 146, "завести по адресу"),
    ("C/tests/api-domains.js", 192, "Порядок доменов"),
    ("C/tests/api-domains.js", 212, "Папка: создать"),
    ("C/tests/api-domains.js", 252, "Папка: удалить"),
    ("C/tests/api-domains.js", 303, "откат переноса"),
    ("C/tests/api-cluster.js", 112, "Приём в домен"),
    ("C/tests/api-cluster.js", 141, "Приём шагом move"),
    ("C/tests/api-cluster.js", 151, "createdId"),
    ("C/tests/api-pages.js", 208, "/objects/delete"),
    ("C/tests/api-pages.js", 218, "больше selectMax"),
    ("C/tests/harness.js", 197, "Вид, с которым тест"),
    ("C/tests/harness.js", 200, "usableKind"),
    ("C/tests/harness.js", 215, "cap:"),
    ("C/tests/harness.js", 221, "under:"),
    ("C/tests/harness.js", 295, "Операции из needs"),
    ("C/tests/harness.js", 302, "waived.add"),
    ("C/tests/harness.js", 332, "Покрытие"),
    ("C/tests/harness.js", 336, "uncovered"),
    ("C/tests/api-archive.js", 96, "backup"),
    ("C/tests/api-archive.js", 125, "Архив не принимает"),
    ("C/tests/api-archive.js", 330, "Срок и глубина"),
    ("C/tests/api-archive.js", 345, "Предзапись"),
    ("C/index.html", 4439, "nodeToUnit"),
    ("C/index.html", 4623, "Удалить выбранное"),
    ("C/index.html", 4637, 'API.post("/units"'),
    ("C/index.html", 4644, "unitAction"),
    ("C/index.html", 4904, "/units/validate"),
    ("C/index.html", 4932, "creatable"),
    ("C/index.html", 4967, 'API.post("/units"'),
    ("C/index.html", 5019, "/actions/"),
    ("C/index.html", 5450, 'API.post("/units"'),
    ("C/index.html", 31745, 'unitAction(id,"format")'),
    ("C/index.html", 32006, "Хранилище формы"),
    ("C/index.html", 32028, "POST /kinds/{kind}/actions/check"),
    ("C/index.html", 32044, "unitsCreate"),
    ("C/index.html", 32069, "parentId:a.id"),
    ("C/index.html", 32962, "kindAction"),
    ("C/index.html", 37773, "scheduleDelete"),
    ("C/index.html", 37808, "unitsDelete"),
    ("W/simulate_caps.p13-s1.out.txt", 2, "PASS 118, FAIL 82, SKIP 239"),
    ("W/simulate_caps.p13-s2.out.txt", 2, "PASS 130, FAIL 86, SKIP 223"),
    ("W/simulate_caps.p13-s3.out.txt", 2, "PASS 129, FAIL 91, SKIP 219"),
    ("W/tests_p13_inventory.out.txt", 7, "total=38"),
    ("W/tests_p13_inventory.out.txt", 85, "total=12"),
    ("W/tests_p13_inventory.out.txt", 111, "total=0"),
    ("W/fixture_p13_inventory.out.txt", 1, "units=342 kinds=19"),
    ("W/fixture_p13_inventory.out.txt", 2, "network=0 discovery=0"),
]
REQUIRED = [
    "Рекомендован S2",
    "38 новых `PASS`",
    "ещё 12 `PASS`",
    "S3 не даёт ни одного нового `PASS`",
    "Н-68. Создание устройств и номер.",
    "Н-69. Поиск и MAC.",
    "Н-70. Потоки и команды камеры.",
    "Н-71. Хранилища, тома и форматирование.",
    "Н-72. Привязки и состояние записи.",
    "Н-73. Приём и перенос серверов.",
    "cap:volume:delete",
    "createParents",
    "2026-11-17-074420Z-ngp-delete-revert-scope-request.md",
]


def expand(path):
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
    token = re.compile(r"`([^`\s]*?\.(?:json|js|html|go|md|py|txt|yaml|proto))?:(\d+)(?:-(\d+))?`")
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
