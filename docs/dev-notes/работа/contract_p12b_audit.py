#!/usr/bin/env python3
"""Проверяет опорные строки, ссылки, выводы и количества заметки 1.2б."""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "контракт-1.2б.md")
ABBR = {"C": "../consolem", "W": "docs/dev-notes/работа"}

ANCHORS = [
    ("tests/acceptance/manifest.yaml", 2, "consolem: 590e3cc"),
    ("tests/acceptance/manifest.yaml", 308, 'id: "1.1"'),
    ("tests/acceptance/manifest.yaml", 317, "required:"),
    ("tests/acceptance/manifest.yaml", 338, "Устройство: без If-Match"),
    ("tests/acceptance/manifest.yaml", 339, "allowed_skip:"),
    ("tests/acceptance/manifest.yaml", 341, "known_fail:"),
    ("C/api/openapi.json", 10194, "payload — шаг (OperationItem) и счётчики"),
    ("C/api/openapi.json", 10195, "payload — итог (state, ok, failed, cancelled)"),
    ("C/api/openapi.json", 10226, '"payload"'),
    ("C/api/openapi.json", 10229, "additionalProperties"),
    ("C/api/openapi.json", 10254, "required"),
    ("C/api/openapi.json", 10255, '"id"'),
    ("C/api/openapi.json", 10256, '"type"'),
    ("C/api/openapi.json", 10257, '"at"'),
    ("C/api/openapi.json", 10635, '"OperationItem"'),
    ("C/api/openapi.json", 10639, '"index"'),
    ("C/api/openapi.json", 10640, '"targetId"'),
    ("C/api/openapi.json", 10641, '"state"'),
    ("C/api/openapi.json", 10642, '"code"'),
    ("C/api/openapi.json", 10675, '"version"'),
    ("C/api/openapi.json", 10679, '"createdId"'),
    ("C/api/openapi.json", 10684, '"params"'),
    ("C/api/openapi.json", 448, '"/operations/{operationId}/cancel"'),
    ("C/api/openapi.json", 450, '"operationId": "cancelOperation"'),
    ("C/api/openapi.json", 467, '"200"'),
    ("C/api/openapi.json", 477, '"404"'),
    ("C/api/openapi.json", 480, '"409"'),
    ("C/api/openapi.json", 490, "невыполненные шаги — cancel"),
    ("C/api/openapi.json", 495, '"operationId": "retryFailedOperation"'),
    ("C/api/openapi.json", 499, "новой операцией"),
    ("C/api/openapi.json", 500, "свежая версия не подставляется"),
    ("C/api/openapi.json", 513, '"202"'),
    ("C/api/openapi.json", 523, '"404"'),
    ("C/api/openapi.json", 526, '"409"'),
    ("C/api/openapi.json", 545, "стопка"),
    ("C/api/openapi.json", 590, "последней отменённой"),
    ("C/api/openapi.json", 10705, '"Operation"'),
    ("C/api/openapi.json", 10758, '"retryOf"'),
    ("C/api/BACKEND.md", 115, "текущий доходит до конца"),
    ("C/api/BACKEND.md", 119, "Повтор с тем же ключом"),
    ("C/api/BACKEND.md", 122, "operation.progress"),
    ("C/api/server.js", 583, "let ops = new Map()"),
    ("C/api/server.js", 585, "let redoStack = []"),
    ("C/api/server.js", 599, "ops = new Map()"),
    ("C/api/server.js", 600, "redoStack = []"),
    ("C/api/server.js", 2292, "function undoTop"),
    ("C/api/server.js", 2301, "function redoReason"),
    ("C/api/server.js", 2305, "Одиночная правка"),
    ("C/api/server.js", 2315, '"operation.finished"'),
    ("C/api/server.js", 2384, "function finish"),
    ("C/api/server.js", 2391, "payload: { state: v.state, ok: v.ok, failed: v.failed, cancelled: v.cancelled }"),
    ("C/api/server.js", 2446, "payload: { item: v.items[item.index], done: v.done, total: v.total }"),
    ("C/api/server.js", 5279, '"/operations/{id}/cancel"'),
    ("C/api/server.js", 5283, '"BUSY"'),
    ("C/api/server.js", 5285, 'state: "cancel", code: null'),
    ("C/api/server.js", 5288, "status: 200"),
    ("C/api/server.js", 5293, '"/operations/{id}/retry-failed"'),
    ("C/api/server.js", 5297, 'x.state === "fail"'),
    ("C/api/server.js", 5298, '"BUSY"'),
    ("C/api/server.js", 5303, "const again"),
    ("C/api/server.js", 5304, "retryOf: op.id"),
    ("C/api/server.js", 6021, "idempotencyKey"),
    ("C/api/server.js", 6023, "answered.get"),
    ("C/tests/api-hardware.js", 41, "без If-Match"),
    ("C/tests/api-hardware.js", 43, "428"),
    ("C/tests/api-hardware.js", 47, "412"),
    ("C/tests/api-hardware.js", 84, "план карточки"),
    ("C/tests/api-hardware.js", 101, "env.finished"),
    ("C/tests/api-hardware.js", 109, "[3, 1]"),
    ("C/tests/api-hardware.js", 160, "Операция с wait"),
    ("C/tests/api-hardware.js", 179, "[3, 1]"),
    ("C/tests/api-hardware.js", 186, "idempotencyKey"),
    ("C/tests/api-hardware.js", 192, "b.body.id, a.body.id"),
    ("C/tests/api-hardware.js", 225, "/cancel"),
    ("C/tests/api-hardware.js", 226, 'state, "cancel"'),
    ("C/tests/api-hardware.js", 228, "после отмены"),
    ("C/tests/api-hardware.js", 280, "/cancel"),
    ("C/tests/api-hardware.js", 282, "cancelled"),
    ("C/tests/api-hardware.js", 284, '"BUSY"'),
    ("C/tests/api-hardware.js", 287, "Повторить неудачные"),
    ("C/tests/api-hardware.js", 294, "202"),
    ("C/tests/api-hardware.js", 295, "retryOf"),
    ("C/tests/api-hardware.js", 296, "SERVER_OFFLINE"),
    ("C/tests/api-hardware.js", 298, '"BUSY"'),
    ("C/tests/harness.js", 171, "Операция завершилась"),
    ("C/tests/harness.js", 174, "/operations/${id}"),
    ("C/tests/harness.js", 179, 'POST", "/operations'),
    ("C/tests/harness.js", 316, "ConsolemContract.problems"),
    ("C/tests/harness.js", 324, "for (const op of undeclared)"),
    ("C/tests/ui-cluster.js", 170, "operation.progress"),
    ("C/tests/ui-cluster.js", 172, "operation.progress"),
    ("C/index.html", 7451, 'API.post("/operations"'),
    ("C/index.html", 8823, "PATCH /units/{uid}"),
    ("C/index.html", 8839, "API.patch"),
    ("C/index.html", 35123, "function opFollow"),
    ("C/index.html", 35124, "op.state"),
    ("C/index.html", 35127, "opWait.set"),
    ("C/index.html", 37504, "function apiQueueCall"),
    ("C/index.html", 37506, "q.api=op.id"),
    ("C/index.html", 37515, "payload?.item?.targetId"),
    ("C/index.html", 37525, "m.payload.item"),
    ("C/index.html", 37528, "createdId"),
    ("C/index.html", 37538, "queueFinish"),
    ("C/index.html", 37581, "function queueFinish"),
    ("C/index.html", 37644, "только шаги, которые ещё не начались"),
    ("C/index.html", 4585, "wait:true"),
    ("C/index.html", 4587, "cur.state"),
]

REQUIRED = [
    "21 обязательной строки",
    "payload.item`, `done`, `total",
    "`state`, `ok`, `failed`, `cancelled",
    "три `operation.progress` и один `operation.finished`",
    "409 BUSY",
    "новым id и `retryOf`",
    "Ни одну не нужно переносить в `known_fail`",
    "только `op.id`",
    "П-54",
    "П-56",
    "2026-11-16-105437Z-ngp-idempotency-key-body-request.md",
    "2026-11-16-105437Z-ngp-operation-undo-scope-request.md",
    "107 опор, 76 ссылок-диапазонов, 13 обязательных фраз, 7 проверок количеств; расхождений 0",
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


def counts():
    print("== Количества ==")
    manifest = read("tests/acceptance/manifest.yaml")
    required = [x for x in manifest[316:338] if x.startswith('      - "')]
    server_progress = read(expand("C/api/server.js"))[2445]
    server_finished = read(expand("C/api/server.js"))[2390]
    item_required = read(expand("C/api/openapi.json"))[10638:10643]
    hardware = read(expand("C/tests/api-hardware.js"))
    event_assertions = [x for x in hardware if "seen.filter" in x and "operation.finished" in x]
    drafts = [
        "api/requests/2026-11-16-105437Z-ngp-idempotency-key-body-request.md",
        "api/requests/2026-11-16-105437Z-ngp-operation-undo-scope-request.md",
    ]
    values = {
        "required_1.1": len(required),
        "progress_payload_fields": sum(k in server_progress for k in ("item:", "done:", "total:")),
        "operation_item_required": sum(bool(re.match(r'\s+"[A-Za-z]+",?$', x)) for x in item_required),
        "finished_payload_fields": sum(k in server_finished for k in ("state:", "ok:", "failed:", "cancelled:")),
        "api_event_count_assertions": len(event_assertions),
        "request_drafts": sum(os.path.isfile(os.path.join(ROOT, x)) for x in drafts),
    }
    expected = {
        "required_1.1": 21,
        "progress_payload_fields": 3,
        "operation_item_required": 4,
        "finished_payload_fields": 4,
        "api_event_count_assertions": 2,
        "request_drafts": 2,
    }
    bad = 0
    for key, value in values.items():
        ok = value == expected[key]
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {key}={value} (ожидалось {expected[key]})")
    note = open(NOTE, encoding="utf-8").read().splitlines()
    start = next(i for i, x in enumerate(note) if x.startswith("### 3.2."))
    end = next(i for i in range(start + 1, len(note)) if note[i].startswith("### 3.3."))
    rows = [x for x in note[start:end] if x.startswith("| ") and not x.startswith("|---") and "Строка 1.1" not in x]
    ok = len(rows) == len(required)
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] note_required_rows={len(rows)} (ожидалось {len(required)})")
    print(f"Всего количеств: {len(values) + 1}, расхождений: {bad}\n")
    return bad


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
    errors = counts() + anchors() + audit() + required()
    print(f"\nИТОГ: расхождений {errors}")
    raise SystemExit(bool(errors))
