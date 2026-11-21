#!/usr/bin/env python3
"""Проверяет опоры, ссылки и количества заметки «контракт-1.3а.md»."""
import json
import os
import re
import sys
from collections import Counter

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "контракт-1.3а.md")
FIXTURE = os.path.join(ROOT, "tests", "fakengp", "data", "one-domain.json")
REPORT = os.path.join(ROOT, "docs", "dev-notes", "работа", "simulate_caps.p13a.out.txt")

ANCHORS = [
    ("C/tests/api-pages.js", 7, "const noServer"),
    ("C/tests/api-pages.js", 199, 'test("Камера-кластер: без сервера'),
    ("C/tests/api-pages.js", 200, "fixturePatch"),
    ("C/tests/api-pages.js", 203, "[true, null, true]"),
    ("C/tests/api-pages.js", 204, 'layout: "servers"'),
    ("C/tests/api-pages.js", 206, 'layout: "detectors"'),
    ("C/tests/api-pages.js", 207, 'layout:detectors'),
    ("C/tests/api-pages.js", 211, 'test("Камера-кластер: сервер'),
    ("C/tests/api-pages.js", 213, "u.hasChildren === false"),
    ("C/tests/api-pages.js", 214, "камера сервера без детей в наборе"),
    ("C/tests/api-pages.js", 217, "observed"),
    ("C/tests/api-pages.js", 218, "fixturePatch"),
    ("C/tests/api-pages.js", 220, "[true, false]"),
    ("C/tests/api-pages.js", 221, 'profile:vms.camera/1'),
    ("C/tests/harness.js", 21, "Набор как есть"),
    ("C/tests/harness.js", 25, "legacyFixture"),
    ("C/tests/harness.js", 234, "needs.push"),
    ("C/tests/harness.js", 405, "for (const t of selected)"),
    ("C/tests/harness.js", 413, "SKIP"),
    ("C/tests/api-units.js", 8, "PLUGIN_NEEDS"),
    ("C/tests/api-units.js", 9, "w2c.example/rows"),
    ("C/tests/api-units.js", 1089, 'test("hasChildren объекта'),
    ("C/tests/api-units.js", 1095, "hasChildren, false"),
    ("C/tests/api-units.js", 1096, "hasChildren, true"),
    ("C/api/BACKEND.md", 345, "Unit.hasChildren"),
    ("C/api/BACKEND.md", 366, "документ"),
    ("C/api/BACKEND.md", 379, "hasChildren"),
    ("C/api/BACKEND.md", 382, "Камера-кластер"),
    ("C/api/openapi.json", 6041, '"$ref": "#/components/schemas/Unit"'),
    ("C/api/openapi.json", 6133, '"$ref": "#/components/schemas/Unit"'),
    ("C/api/openapi.json", 6198, '"$ref": "#/components/schemas/Unit"'),
    ("C/api/openapi.json", 10689, '"entity.changed"'),
    ("C/api/openapi.json", 10725, '"payload"'),
    ("C/api/openapi.json", 18829, '"required"'),
    ("C/api/openapi.json", 18930, '"hasChildren"'),
    ("C/api/openapi.json", 18931, '"type": "boolean"'),
    ("C/api/server.js", 381, "Старые разделы"),
    ("C/api/server.js", 2840, "Стрелка узла"),
    ("C/api/server.js", 2844, "unitHasKids"),
    ("C/api/server.js", 3195, "out.hasChildren = unitHasKids"),
    ("C/api/server.js", 4697, "return one(unitView(u))"),
    ("C/api/profiles.js", 1109, "treeHasChildren"),
    ("tests/fakengp/data/one-domain.json", 10485, "30000041-0000-4000-8000-000000000000"),
    ("tests/fakengp/data/one-domain.json", 10487, '"parentId": null'),
    ("tests/fakengp/data/one-domain.json", 10489, "Запасной вход"),
    ("tests/fakengp/data/one-domain.json", 13519, '"kind": "stream"'),
    ("tests/fakengp/data/one-domain.json", 13520, "30000041-0000-4000-8000-000000000000"),
    ("tests/fakengp/data/one-domain.json", 13538, '"kind": "stream"'),
    ("tests/fakengp/data/one-domain.json", 13539, "30000041-0000-4000-8000-000000000000"),
    ("tests/fakengp/fixture.go", 127, "Status"),
    ("tests/fakengp/fixture.go", 128, "Link"),
    ("tests/fakengp/fixture.go", 357, 'u.Props["serverId"]'),
    ("internal/httpapi/tree.go", 94, "Эталон"),
    ("internal/httpapi/tree.go", 100, "idx.Children"),
    ("tests/acceptance/manifest.yaml", 473, "runKindAction"),
    ("tests/acceptance/manifest.yaml", 495, "Камера-кластер: сервер"),
    ("tests/acceptance/manifest.yaml", 517, "Камера-кластер: без сервера"),
    ("docs/plans/1.3а-контракт-0.35.md", 200, "api-pages.js:211"),
    ("W/simulate_caps.p13a.out.txt", 2, "PASS 150, FAIL 2, SKIP 342"),
    ("W/simulate_caps.p13a.out.txt", 241, "PASS"),
    ("W/simulate_caps.p13a.out.txt", 242, "PASS"),
    ("W/simulate_caps.p13a.out.txt", 253, "FAIL"),
    ("W/simulate_caps.p13a.out.txt", 487, "SKIP"),
]

UNIT_ROWS = [
    "Камера-кластер: без сервера и родителя, hasChildren — «может быть»; в дереве — под доменом",
    "Камера-кластер: сервер в status.observed.serverId — не кластер, hasChildren как у камеры со свойством serverId",
    "hasChildren объекта: потоки дочерними не считаются, дочерние объекты — считаются; как в узле дерева",
]


def resolve(path):
    if path.startswith("../consolem/"):
        return os.path.normpath(os.path.join(ROOT, path))
    if path.startswith("C/"):
        return os.path.normpath(os.path.join(ROOT, "..", "consolem", path[2:]))
    if path.startswith("W/"):
        return os.path.join(ROOT, "docs", "dev-notes", "работа", path[2:])
    if path == "F":
        return FIXTURE
    return os.path.join(ROOT, path)


cache = {}


def lines_of(path):
    if path not in cache:
        full = resolve(path)
        try:
            with open(full, encoding="utf-8") as src:
                cache[path] = src.read().splitlines()
        except OSError:
            cache[path] = None
    return cache[path]


bad = 0
for path, number, expected in ANCHORS:
    lines = lines_of(path)
    ok = lines is not None and 1 <= number <= len(lines) and expected in lines[number - 1]
    if not ok:
        bad += 1
        actual = "файл или строка отсутствует" if lines is None or number > len(lines) else lines[number - 1].strip()
        print(f"ПЛОХО опора {path}:{number}: ожидалось {expected!r}; получено {actual!r}")
print(f"опор: {len(ANCHORS)}")

with open(FIXTURE, encoding="utf-8") as src:
    fixture = json.load(src)
units = fixture["units"]
children = {}
for unit in units:
    children.setdefault(unit.get("parentId"), []).append(unit)

root_with_server = [
    u for u in units
    if u.get("kind") == "camera" and u.get("parentId") is None and isinstance((u.get("properties") or {}).get("serverId"), str)
]
plain = [
    u for u in root_with_server
    if not any(c.get("kind") not in ("stream", "w2c.example/rows") for c in children.get(u["uid"], []))
]
observed_server = [
    u for u in units
    if u.get("kind") == "camera" and ((u.get("status") or {}).get("observed") or {}).get("serverId") is not None
]
clusters = [
    u for u in units
    if u.get("kind") == "camera" and u.get("parentId") is None
    and (u.get("properties") or {}).get("serverId") is None
    and ((u.get("status") or {}).get("observed") or {}).get("serverId") is None
]
only_streams = [u for u in units if u.get("kind") == "camera" and children.get(u["uid"]) and all(c.get("kind") == "stream" for c in children[u["uid"]])]
with_devices = [u for u in units if u.get("kind") == "camera" and any(c.get("kind") not in ("stream", "w2c.example/rows") for c in children.get(u["uid"], []))]
layouts = [x["id"] for x in fixture["layouts"]]
print(f"набор: корневых камер со строковым properties.serverId — {len(root_with_server)}")
print(f"набор: кандидатов plain — {len(plain)}; только потоки — {len(only_streams)}; с дочерними объектами — {len(with_devices)}")
print(f"набор: камер с status.observed.serverId — {len(observed_server)}; исходных камер-кластеров — {len(clusters)}")
print(f"набор: раскладок — {len(layouts)}: {', '.join(sorted(layouts))}")
print("пример plain: " + json.dumps({"uid": plain[0]["uid"], "name": plain[0]["name"], "children": [c["kind"] for c in children[plain[0]["uid"]]]}, ensure_ascii=False))

expected_counts = (78, 76, 76, 2, 0, 0, 4)
actual_counts = (len(root_with_server), len(plain), len(only_streams), len(with_devices), len(observed_server), len(clusters), len(layouts))
if actual_counts != expected_counts:
    bad += 1
    print(f"ПЛОХО количества: ожидались {expected_counts}, получены {actual_counts}")

with open(REPORT, encoding="utf-8") as src:
    report_lines = src.read().splitlines()
statuses = []
for name in UNIT_ROWS:
    found = [line for line in report_lines if name in line]
    if len(found) != 1:
        bad += 1
        print(f"ПЛОХО строка отчёта {name!r}: найдено {len(found)}")
        continue
    status = found[0].split(None, 1)[0]
    statuses.append(status)
    print(f"отчёт Unit.hasChildren: {status} {name}")
counts = Counter(statuses)
print(f"строк Unit.hasChildren: {len(statuses)}; PASS {counts['PASS']}, FAIL {counts['FAIL']}, SKIP {counts['SKIP']}")
if (len(statuses), counts["PASS"], counts["FAIL"], counts["SKIP"]) != (3, 2, 0, 1):
    bad += 1
    print("ПЛОХО итог по строкам Unit.hasChildren")

with open(NOTE, encoding="utf-8") as src:
    note = src.read()
reference_re = re.compile(r"(?<![\w/.-])((?:\.\./consolem/|C/|W/)[^:\s`]+|F|(?:api|docs|internal|tests)/[^:\s`]+):(\d+)(?:-(\d+))?")
references = 0
for match in reference_re.finditer(note):
    path, first, last = match.groups()
    first, last = int(first), int(last or first)
    references += 1
    lines = lines_of(path)
    ok = lines is not None and 1 <= first <= last <= len(lines)
    if not ok:
        bad += 1
        size = None if lines is None else len(lines)
        print(f"ПЛОХО ссылка {path}:{first}-{last}; строк в файле: {size}")
        continue
    print(f"ok {path}:{first}{'-' + str(last) if last != first else ''} | {lines[first - 1].strip()[:110]}")
print(f"ссылок-диапазонов: {references}")
print(f"расхождений: {bad}")
sys.exit(1 if bad else 0)
