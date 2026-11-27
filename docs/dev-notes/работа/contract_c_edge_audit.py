#!/usr/bin/env python3
"""Инвентарь и аудит заметки о встроенных хранилищах consolem (К-Е1…К-Е5)."""
from collections import Counter
from pathlib import Path
import json
import re
import sys

ROOT = Path(__file__).resolve().parents[3]
C = ROOT.parent / "consolem"
NOTE = ROOT / "docs/dev-notes/контракт-с-встроенные-хранилища.md"
MANIFEST = ROOT / "tests/acceptance/manifest.yaml"

# needs приведены с учётом общих констант api-edge.js:24 и api-archive.js:185.
DIRECT = [
    ("api-archive.js", 51, ["createUnits", "kind:archive.edge"], "catalog"),
    ("api-archive.js", 66, ["createUnits", "patchUnit", "kind:archive.edge"], "write"),
    ("api-archive.js", 93, ["patchUnit", "deleteUnit", "kind:archive.edge", "kind:camera"], "write"),
    ("api-archive.js", 187, ["patchUnit", "kind:storage", "kind:camera"], "write"),
    ("api-archive.js", 199, ["patchUnit", "kind:storage", "kind:camera"], "write"),
    ("api-archive.js", 215, ["patchUnit", "deleteUnit", "kind:camera"], "write"),
    ("api-archive.js", 232, ["patchUnit", "kind:storage", "kind:camera"], "write"),
    ("api-archive.js", 257, ["patchUnit", "kind:storage", "kind:camera"], "write"),
    ("api-archive.js", 268, ["createArchiveWatch"], "write"),
    ("api-archive.js", 293, ["patchUnit", "kind:storage"], "write"),
    ("api-archive.js", 308, ["patchUnit", "kind:storage", "kind:camera"], "write"),
    ("api-archive.js", 373, ["patchUnit", "kind:storage", "kind:camera"], "write"),
    ("api-archive.js", 398, ["createArchiveWatch", "kind:storage"], "write"),
    ("api-archive.js", 420, ["createArchiveWatch", "deleteUnit", "kind:storage"], "write"),
    ("api-devices.js", 242, ["kind:sensor", "createUnits", "patchUnit"], "write"),
]
EDGE_NEEDS = ["patchUnit", "implements:vms.edge/1"]
for line, extra in [
    (41, ["kind:storage"]),
    (73, ["kind:camera"]),
    (105, ["kind:ipsrv"]),
    (124, ["kind:storage"]),
    (149, ["clock", "kind:storage"]),
    (175, ["clock", "kind:storage"]),
    (192, ["clock", "kind:storage"]),
    (220, ["clock", "kind:storage", "createRule"]),
    (277, ["createRule", "kind:camera"]),
    (296, ["createRule", "kind:storage"]),
    (311, ["clock", "kind:camera"]),
    (334, ["kind:storage", "createRule"]),
    (349, ["kind:ipsrv"]),
    (368, ["kind:camera"]),
    (383, ["kind:ipsrv"]),
    (401, ["clock", "kind:storage"]),
    (426, ["clock", "kind:storage"]),
    (444, ["kind:camera"]),
]:
    DIRECT.append(("api-edge.js", line, EDGE_NEEDS + extra + ["profile:vms.edge/1"], "read-writable" if line == 41 else "write"))

ADJACENT = [
    ("api-storage.js", 187, ["deleteUnit", "revertOperation", "implements:vms.archive/1", "profile:vms.archive/1"]),
    ("api-automation.js", 944, ["kind:camera"]),
]
GENERIC = [
    ("api-units.js", 58, ["listKinds", "getKind", "kind:security_controller/CONTROLLER"]),
    ("api-units.js", 84, ["listKinds"]),
    ("api-units.js", 1074, ["listKinds", "kind:camera"]),
]

one_domain = json.loads((C / "api/fixtures/one-domain.json").read_text(encoding="utf-8"))
demo = json.loads((C / "api/fixtures/demo.json").read_text(encoding="utf-8"))
backend = json.loads((ROOT / "internal/kinds/data/kinds.json").read_text(encoding="utf-8"))
openapi = json.loads((C / "api/openapi.json").read_text(encoding="utf-8"))
manifest_lines = MANIFEST.read_text(encoding="utf-8").splitlines()
raw_units = one_domain["units"]
backend_kinds = backend["items"]
backend_profiles = backend["profiles"]

caps_text = (ROOT / "internal/caps/caps.go").read_text(encoding="utf-8")
declared_block = re.search(r"var Declared = \[\]string\{(.*?)\n\}", caps_text, re.S).group(1)
operations = set(re.findall(r'"([A-Za-z0-9]+)"', declared_block))


def test_name(file, line):
    text = (C / "tests" / file).read_text(encoding="utf-8").splitlines()[line - 1]
    quoted = re.findall(r'"((?:[^"\\]|\\.)*)"', text)
    if not quoted:
        raise AssertionError(f"{file}:{line}: не найдено имя теста: {text}")
    return quoted[1] if text.lstrip().startswith("kindTest(") else quoted[0]


def usable_kind(code):
    desc = next((k for k in backend_kinds if k.get("kind") == code), None)
    return bool(desc and ("create" in (desc.get("capabilities") or []) or any(u.get("kind") == code for u in raw_units)))


def lacks(needs):
    missing = []
    for need in needs:
        if need == "clock":
            if one_domain is not None:  # приёмка этапа С идёт с clock=real
                missing.append(need)
        elif need.startswith("kind:"):
            if not usable_kind(need[5:]):
                missing.append(need)
        elif need.startswith("implements:"):
            profile = need[11:]
            if not any(profile in (k.get("implements") or []) and usable_kind(k.get("kind")) for k in backend_kinds):
                missing.append(need)
        elif need.startswith("profile:"):
            profile = need[8:].split("@", 1)[0]
            if not any(p.get("id") == profile for p in backend_profiles):
                missing.append(need)
        elif need not in operations and need != "testEvent":
            missing.append(need)
    return missing


def manifest_entries(name):
    required, known = [], []
    escaped = re.escape(name)
    for number, line in enumerate(manifest_lines, 1):
        if re.search(r'- \{test: "' + escaped + r'"', line):
            known.append(number)
        if re.search(r'- "' + escaped + r'"', line):
            required.append(number)
    return required, known


def status(name, needs, runtime_skip=None):
    required, known = manifest_entries(name)
    if known:
        return f"known_fail M:{known[-1]}; RUN/FAIL"
    missing = lacks(needs)
    if runtime_skip:
        missing.append(runtime_skip)
    if missing:
        return "вне списков; SKIP " + ", ".join(missing)
    if required:
        return f"required M:{required[-1]}; RUN"
    return "вне списков; RUN"


errors = []
rows = []
print("== Прямые тесты ==")
for file, line, needs, slice_kind in DIRECT:
    name = test_name(file, line)
    current = status(name, needs)
    rows.append((file, line, name, needs, slice_kind, current))
    print(f"{file}:{line} | {slice_kind} | {current} | {name} | needs={','.join(needs)}")

print("\n== Смежные тесты ==")
for file, line, needs in ADJACENT:
    name = test_name(file, line)
    current = status(name, needs, "createRule" if file == "api-automation.js" else None)
    print(f"{file}:{line} | {current} | {name} | needs={','.join(needs)}")

print("\n== Общие тесты каталога ==")
for file, line, needs in GENERIC:
    name = test_name(file, line)
    current = status(name, needs)
    print(f"{file}:{line} | {current} | {name} | needs={','.join(needs)}")

print("\n== Количества ==")
print("DIRECT_TOTAL", len(rows))
print("DIRECT_BY_FILE", dict(sorted(Counter(r[0] for r in rows).items())))
print("DIRECT_SLICES", dict(sorted(Counter(r[4] for r in rows).items())))
print("DIRECT_KNOWN_FAIL", sum(r[5].startswith("known_fail") for r in rows))
print("DIRECT_SKIP", sum("; SKIP " in r[5] for r in rows))
print("DIRECT_REQUIRED", sum(r[5].startswith("required") for r in rows))
print("EDGE_CLOCK_REAL_SKIP", sum(r[0] == "api-edge.js" and "clock" in r[3] for r in rows))
print("READ_ONLY_CATALOG_CANDIDATES", sum(r[4] == "catalog" for r in rows))
print("BACKEND_KINDS", len(backend_kinds))
print("BACKEND_EDGE_PROFILE", sum(p.get("id") == "vms.edge/1" for p in backend_profiles))
print("BACKEND_EDGE_IMPLEMENTERS", sum("vms.edge/1" in (k.get("implements") or []) for k in backend_kinds))
print("BACKEND_STORAGE_KIND", sum(k.get("kind") == "storage" for k in backend_kinds))
print("BACKEND_ARCHIVE_EDGE_KIND", sum(k.get("kind") == "archive.edge" for k in backend_kinds))
for label, data in [("ONE_DOMAIN", one_domain), ("DEMO", demo)]:
    print(label + "_KINDS", len(data["kinds"]))
    print(label + "_UNITS", len(data["units"]))
    print(label + "_STORAGE_UNITS", sum(u.get("kind") == "storage" for u in data["units"]))
    print(label + "_ARCHIVE_EDGE_UNITS", sum(u.get("kind") == "archive.edge" for u in data["units"]))
    print(label + "_EDGE_PROFILE", sum(p.get("id") == "vms.edge/1" for p in data["profiles"]))
edge_profile = next(p for p in backend_profiles if p.get("id") == "vms.edge/1")
print("EDGE_PROFILE_PROPERTIES", len(edge_profile["properties"]))
print("EDGE_PROFILE_STATUS", len(edge_profile["status"]))
archive_edge = next(k for k in one_domain["kinds"] if k.get("kind") == "archive.edge")
print("ARCHIVE_EDGE_X_FIELDS", len(archive_edge["x-archive"]))
print("ARCHIVE_EDGE_X_VALUES", json.dumps(archive_edge["x-archive"], ensure_ascii=False, sort_keys=True))
schemas = openapi["components"]["schemas"]
print("UNIT_REQUIRED", len(schemas["Unit"]["required"]))
print("EDGE_STATUS_REQUIRED", len(schemas["EdgeReplicationStatus"]["required"]))
print("EDGE_GAP_REQUIRED", len(schemas["EdgeReplicationGap"]["required"]))
print("X_ARCHIVE_REQUIRED", len(schemas["UnitKind"]["properties"]["x-archive"]["required"]))

expected = {
    "DIRECT_TOTAL": 33,
    "DIRECT_KNOWN_FAIL": 1,
    "DIRECT_SKIP": 32,
    "DIRECT_REQUIRED": 0,
    "EDGE_CLOCK_REAL_SKIP": 7,
    "READ_ONLY_CATALOG_CANDIDATES": 1,
    "BACKEND_KINDS": 8,
    "BACKEND_EDGE_PROFILE": 1,
    "BACKEND_EDGE_IMPLEMENTERS": 0,
    "EDGE_PROFILE_PROPERTIES": 4,
    "EDGE_PROFILE_STATUS": 3,
    "ARCHIVE_EDGE_X_FIELDS": 10,
}
actual = {
    "DIRECT_TOTAL": len(rows),
    "DIRECT_KNOWN_FAIL": sum(r[5].startswith("known_fail") for r in rows),
    "DIRECT_SKIP": sum("; SKIP " in r[5] for r in rows),
    "DIRECT_REQUIRED": sum(r[5].startswith("required") for r in rows),
    "EDGE_CLOCK_REAL_SKIP": sum(r[0] == "api-edge.js" and "clock" in r[3] for r in rows),
    "READ_ONLY_CATALOG_CANDIDATES": sum(r[4] == "catalog" for r in rows),
    "BACKEND_KINDS": len(backend_kinds),
    "BACKEND_EDGE_PROFILE": sum(p.get("id") == "vms.edge/1" for p in backend_profiles),
    "BACKEND_EDGE_IMPLEMENTERS": sum("vms.edge/1" in (k.get("implements") or []) for k in backend_kinds),
    "EDGE_PROFILE_PROPERTIES": len(edge_profile["properties"]),
    "EDGE_PROFILE_STATUS": len(edge_profile["status"]),
    "ARCHIVE_EDGE_X_FIELDS": len(archive_edge["x-archive"]),
}
for key, wanted in expected.items():
    if actual[key] != wanted:
        errors.append(f"инвентарь {key}: {actual[key]} != {wanted}")

# Ключевые опоры: (путь относительно C или ROOT, строка, фрагмент).
ANCHORS = [
    (C / "api/profiles/vms.edge.md", 8, "Виды эталонного набора: `storage`"),
    (C / "api/profiles/vms.edge.md", 14, "`replication`"),
    (C / "api/profiles/vms.edge.md", 23, "Есть в каждом объекте перечня"),
    (C / "api/profiles/vms.edge.md", 24, "Нет значения — true"),
    (C / "api/profiles/vms.edge.md", 25, "Нет значения — true"),
    (C / "api/profiles/vms.archive.md", 8, "`archive.edge`"),
    (C / "api/BACKEND.md", 170, "Виды хранилищ"),
    (C / "api/BACKEND.md", 171, "`replicaFrom` у камеры"),
    (C / "api/BACKEND.md", 174, "заводится сам"),
    (C / "api/README.md", 273, "Профиль `vms.edge/1`"),
    (C / "api/README.md", 277, "`replication.changed`"),
    (C / "api/fixtures/one-domain.json", 1368, '"kind": "archive.edge"'),
    (C / "api/fixtures/one-domain.json", 1496, '"recordModes": []'),
    (C / "api/fixtures/one-domain.json", 1498, '"serverWide": true'),
    (C / "api/fixtures/one-domain.json", 1504, '"address": "disk"'),
    (C / "api/fixtures/one-domain.json", 9552, '"kind": "archive.edge"'),
    (C / "api/fixtures/demo.json", 6828, '"kind": "storage"'),
    (C / "api/fixtures/demo.json", 6835, '"parents"'),
    (C / "api/fixtures/demo.json", 6840, '"vms.edge/1"'),
    (C / "api/fixtures/demo.json", 6843, '"bulkSet"'),
    (C / "api/openapi.json", 10704, "replication.changed"),
    (C / "api/openapi.json", 18601, '"serverRequired"'),
    (C / "api/openapi.json", 18921, "у обычного — writable: []"),
    (C / "api/openapi.json", 19576, '"state"'),
    (C / "api/openapi.json", 19577, '"gaps"'),
    (C / "tests/harness.js", 257, "usableKind"),
    (C / "tests/harness.js", 290, 'n.startsWith("implements:")'),
    (C / "tests/api-archive.js", 59, "assert.eq(archives.map"),
    (C / "tests/api-archive.js", 312, '"одна карта в наборе"'),
    (C / "tests/api-archive.js", 319, 'plain.writable, ["replication"]'),
    (C / "tests/api-edge.js", 20, "const S ="),
    (C / "tests/api-edge.js", 47, 'all.writable, ["replication"]'),
    (C / "index.html", 4591, "function profileKinds"),
    (C / "index.html", 14463, "edgeOn()"),
    (C / "index.html", 35421, 'type:r.mode==="all"'),
    (C / "index.html", 35446, "if(!s||typeof s!=="),
    (C / "index.html", 35541, "st.mediaOk!==false"),
    (C / "index.html", 35542, "st.profileG!==false"),
    (C / "index.html", 35552, "function edgePatch"),
    (C / "index.html", 35649, 'if(!edgeOn())return""'),
    (C / "index.html", 35680, "function edgeOn()"),
    (ROOT / "internal/kinds/data/kinds.json", 4453, '"id": "vms.edge/1"'),
    (ROOT / "internal/caps/caps.go", 13, "var Declared"),
    (ROOT / "tests/acceptance/manifest.yaml", 471, "capabilities:"),
    (ROOT / "tests/acceptance/manifest.yaml", 559, "replica: без встроенного хранилища"),
    (ROOT / "scripts/stand-fixture.py", 183, 'result["units"] = copy.deepcopy(units)'),
]
print("\n== Опоры ==")
for path, number, fragment in ANCHORS:
    lines = path.read_text(encoding="utf-8").splitlines()
    ok = number <= len(lines) and fragment in lines[number - 1]
    print(f"{'ok' if ok else 'ПЛОХО'} {path}:{number} | {lines[number - 1].strip()[:140] if number <= len(lines) else 'вне файла'}")
    if not ok:
        errors.append(f"опора {path}:{number}: нет {fragment!r}")

print("\n== Ссылки заметки ==")
if not NOTE.exists():
    errors.append(f"нет заметки {NOTE}")
    note_text = ""
else:
    note_text = NOTE.read_text(encoding="utf-8")
ref_count = 0
for chunk in re.findall(r"`([^`]+)`", note_text):
    match = re.fullmatch(r"(C/[^:\s]+|B/[^:\s]+|N/[^:\s]+|M):(\d+)(?:-(\d+))?", chunk)
    if not match:
        continue
    ref, first, last = match.groups()
    if ref.startswith("C/"):
        path = C / ref[2:]
    elif ref.startswith("B/"):
        path = ROOT / ref[2:]
    elif ref.startswith("N/"):
        path = ROOT / "docs/dev-notes" / ref[2:]
    else:
        path = MANIFEST
    a, b = int(first), int(last or first)
    ref_count += 1
    if not path.exists():
        errors.append(f"ссылка {ref}:{a}-{b}: файла нет")
        print(f"ПЛОХО {chunk}: файла нет")
        continue
    lines = path.read_text(encoding="utf-8").splitlines()
    ok = 1 <= a <= b <= len(lines)
    print(f"{'ok' if ok else 'ПЛОХО'} {chunk} | {lines[a - 1].strip()[:140] if ok else 'вне диапазона'}")
    if not ok:
        errors.append(f"ссылка {ref}:{a}-{b}: вне файла ({len(lines)} строк)")

for token in ["33 прямых", "32 из них", "7 тестов", "37 объектов", "0 реализующих видов"]:
    if token not in note_text:
        errors.append(f"в заметке нет итогового числа/фразы {token!r}")

print("\n== Итог аудита ==")
print("ANCHORS", len(ANCHORS))
print("REFS", ref_count)
print("DIRECT_TESTS", len(rows))
print("DISCREPANCIES", len(errors))
for error in errors:
    print("ПЛОХО", error)
sys.exit(1 if errors else 0)
