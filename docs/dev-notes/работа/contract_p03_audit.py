#!/usr/bin/env python3
"""Проверяет опорные строки и все ссылки заметки контракта 0.3."""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "контракт-0.3-списки-и-поток.md")
ABBR = {"C": "../consolem", "W": "docs/dev-notes/работа"}

ANCHORS = [
    ("C/api/openapi.json", 5428, '"operationId": "listUnits"'),
    ("C/api/openapi.json", 5436, '"name": "limit"'),
    ("C/api/openapi.json", 5582, '"name": "noDetector"'),
    ("C/api/openapi.json", 3187, '"operationId": "stream"'),
    ("C/api/openapi.json", 3217, '"name": "Last-Event-ID"'),
    ("C/api/openapi.json", 4832, '"operationId": "putStreamWatch"'),
    ("C/api/openapi.json", 5162, '"operationId": "testStreamElsewhere"'),
    ("C/api/openapi.json", 10159, '"StreamMessage"'),
    ("C/api/openapi.json", 10255, '"id"'),
    ("C/api/openapi.json", 18521, '"UnitBrief"'),
    ("C/api/BACKEND.md", 120, "Поток событий и досылка"),
    ("C/api/BACKEND.md", 123, "Last-Event-ID"),
    ("C/api/BACKEND.md", 236, "PUT /stream/{clientId}/watch"),
    ("C/api/BACKEND.md", 238, "Domain.stateSummary"),
    ("C/api/BACKEND.md", 450, "status.observed.fault"),
    ("C/api/BACKEND.md", 722, "licenseExceeded"),
    ("C/api/BACKEND.md", 737, "POST /test/stream-elsewhere"),
    ("C/api/server.js", 2586, "const recording"),
    ("C/api/server.js", 2843, "function unitStatusHit"),
    ("C/api/server.js", 2860, "folderFree"),
    ("C/api/server.js", 2842, "hasDetector"),
    ("C/api/server.js", 1152, "function subscribe"),
    ("C/api/server.js", 1158, "stream.reset"),
    ("C/api/server.js", 5194, "watchMax"),
    ("C/api/server.js", 5382, "POST\", \"/test/stream-elsewhere"),
    ("C/api/server.js", 5516, "payload: { status: true }"),
    ("C/api/profiles.js", 55, "function domainSummary"),
    ("C/api/profiles.js", 68, "s.silent++"),
    ("C/tests/api-pages.js", 317, "Поток: stream.hello"),
    ("C/tests/api-pages.js", 349, "Поток: PUT не тому"),
    ("C/tests/api-read.js", 202, "Стенд: устройство"),
    ("C/tests/api-units.js", 870, "Узел дерева"),
    ("C/tests/api-assist.js", 281, "GET /units?noDetector"),
    ("C/tools/check_api.py", 868, "Досылка потока"),
    ("C/index.html", 5639, "API.get(`/units/${m.entityId}`)"),
    ("C/index.html", 5596, "tree.changed"),
    ("C/index.html", 5604, "stream.reset"),
    ("C/index.html", 10057, "function watchReopen"),
    ("W/simulate_caps.p02b.out.txt", 2, "PASS 26, FAIL 94, SKIP 319"),
    ("W/simulate_caps.p03.out.txt", 2, "PASS 27, FAIL 93, SKIP 319"),
    ("W/simulate_caps.p03-patch.out.txt", 2, "PASS 44, FAIL 103, SKIP 292"),
    ("W/tests_p03_inventory.out.txt", 40, "API-PAGES tests=23"),
    ("W/tests_p03_inventory.out.txt", 85, "STREAM outside total=16"),
    ("W/tests_p03_inventory.out.txt", 86, "STREAM types=18"),
    ("W/tests_p03_inventory.out.txt", 88, "LISTUNITS parameters=17"),
    ("internal/index/list.go", 282, "func matchesStatus"),
    ("internal/index/list.go", 260, "f.NoFolder"),
    ("internal/index/list.go", 263, "f.NoRecord"),
    ("internal/sse/stream.go", 96, "Last-Event-ID"),
    ("internal/httpapi/testsupport.go", 45, "testStreamElsewhere"),
    ("tests/acceptance/manifest.yaml", 258, 'until: "0.3"'),
    ("tests/acceptance/manifest.yaml", 264, 'until: "0.3"'),
]


def expand(path):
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


if __name__ == "__main__":
    errors = anchors() + audit()
    print(f"\nИТОГ: расхождений {errors}")
    raise SystemExit(bool(errors))
