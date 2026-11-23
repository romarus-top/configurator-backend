#!/usr/bin/env python3
"""Самопроверка заметки этапа С: опоры, ссылки, таблица и количества."""
from pathlib import Path
import json
import re

ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/контракт-с-стенд.md"
C = ROOT.parent / "consolem"
W = ROOT.parent / "server-vms-course/VMS/11-backend/ru/spec/11.6-backend.norms.md"
text = NOTE.read_text(encoding="utf-8")
errors = []

ANCHORS = [
    ("M/manifest.yaml", 3, "consolem: 5c3d80f"),
    ("M/manifest.yaml", 470, "runKindAction"),
    ("M/run.py", 155, "required = []"),
    ("M/run.py", 159, "passed_before"),
    ("M/run.py", 165, "status != \"PASS\""),
    ("M/run.py", 177, "_baseline_status"),
    ("M/run.py", 353, "def _parser"),
    ("M/run.py", 386, "actual_commit"),
    ("C/tests/harness.js", 24, "CONSOLEM_FIXTURES"),
    ("C/tests/harness.js", 25, "legacyFixture"),
    ("C/tests/harness.js", 100, "resetBody"),
    ("C/tests/harness.js", 347, '"/test/reset"'),
    ("C/tests/harness.js", 370, "loaded"),
    ("C/tests/harness.js", 457, "ConsolemContract.problems"),
    ("C/tests/harness.js", 466, "for (const op of undeclared)"),
    ("C/tests/harness.js", 482, "const called"),
    ("C/tests/api-read.js", 16, "Чтение: каждая коллекция"),
    ("C/tests/api-read.js", 21, "FX[table].length"),
    ("C/tests/api-read.js", 23, "list.map(idOf).sort()"),
    ("C/tests/api-read.js", 68, "Текущий администратор"),
    ("C/tests/api-read.js", 72, "u.id, u.login"),
    ("C/tests/api-read.js", 248, "fixturePatch"),
    ("C/tests/api-read.js", 263, "actAs"),
    ("C/tests/api-read.js", 267, "no-such-login"),
    ("C/tests/api-read.js", 268, 'fixture: "other"'),
    ("C/tests/api-pages.js", 56, "Страницы: вставка"),
    ("C/tests/api-pages.js", 64, "FX.folders.every"),
    ("C/tests/api-pages.js", 101, "Поиск q без fields"),
    ("C/tests/api-pages.js", 108, "d.identifier, d.ip, d.vendor, d.model"),
    ("C/tests/api-pages.js", 158, "бэкенд вправе"),
    ("C/tests/api-pages.js", 162, "sparsePages"),
    ("C/tests/api-pages.js", 181, "один член"),
    ("C/tests/api-pages.js", 183, "hiddenIds"),
    ("C/tests/api-pages.js", 194, "hidden.deviceIds.length - 2"),
    ("C/tests/api-pages.js", 211, "status.observed.serverId"),
    ("C/tests/api-pages.js", 218, "fixturePatch"),
    ("C/tests/api-pages.js", 366, "Дерево: верхний уровень"),
    ("C/tests/api-pages.js", 371, "parentCount > 2"),
    ("C/tests/api-pages.js", 373, 'n.kind === "unalloc"'),
    ("C/tests/api-pages.js", 390, "Дерево: цепочки"),
    ("C/tests/api-pages.js", 403, "Папка: состав"),
    ("C/tests/api-hardware.js", 32, "Устройство: переименовать"),
    ("C/tests/api-hardware.js", 48, "без If-Match"),
    ("C/tests/api-hardware.js", 166, "версия объекта"),
    ("C/tests/api-hardware.js", 197, "шаги проверяются"),
    ("C/tests/api-hardware.js", 201, "if (!alien || !other) return"),
    ("C/tests/api-hardware.js", 447, "Откат одиночных"),
    ("C/tests/api-hardware.js", 455, 'env.call("DELETE"'),
    ("C/tests/api-hardware.js", 462, "const edits"),
    ("C/tests/api-devices.js", 48, "Главный вход"),
    ("C/tests/api-devices.js", 101, "Добавить: дочерний"),
    ("C/tests/api-devices.js", 128, "Определить модель"),
    ("C/tests/api-devices.js", 143, "Удалить устройство"),
    ("C/tests/api-devices.js", 153, 'DELETE", U(cam.id)'),
    ("C/tests/api-devices.js", 165, "Удалить камеру"),
    ("C/tests/api-devices.js", 172, "строк незнакомых видов"),
    ("C/tests/api-devices.js", 186, "Детектор из карточки"),
    ("C/tests/api-devices.js", 1086, "Камера за NAT"),
    ("C/tests/api-devices.js", 1090, "if (!env.frozen) return"),
    ("C/tests/api-storage.js", 18, "length >= 3"),
    ("C/tests/api-storage.js", 41, "Хранилище: создать"),
    ("C/tests/api-storage.js", 68, "Том только"),
    ("C/tests/api-storage.js", 91, "Новое хранилище"),
    ("C/tests/api-domains.js", 15, "const unalloc"),
    ("C/tests/api-domains.js", 16, "unalloc.id"),
    ("C/tests/api-domains.js", 268, "Папка: создать"),
    ("C/tests/api-bulk.js", 6, "const nvr"),
    ("C/tests/api-bulk.js", 7, "nvr.id"),
    ("C/tests/api-archive.js", 24, 'of("edge")'),
    ("C/tests/api-archive.js", 25, 'of("backup")'),
    ("C/tests/api-archive.js", 26, 'of("incidents")'),
    ("C/tests/api-units.js", 349, "fields=vendor"),
    ("C/tests/api-units.js", 938, "запись ядром"),
    ("C/tests/api-units.js", 948, "testKindPath"),
    ("C/tests/api-units.js", 1074, "Профили:"),
    ("C/tests/api-units.js", 1101, "UnitBrief.subtype"),
    ("C/tests/api-access.js", 163, "Справочник: joins"),
    ("C/tests/api-automation.js", 37, "Каталог: события"),
    ("C/tests/api.html", 43, "openapi.js"),
    ("C/tests/api.html", 44, "fixture.js"),
    ("C/tests/api.html", 50, "server.js"),
    ("C/tools/check_stand.py", 35, 'opt("api"'),
    ("C/tools/check_stand.py", 36, 'opt("tests"'),
    ("C/tools/check_stand.py", 90, "os.path.join(ROOT, page)"),
    ("C/tools/build_api.py", 28, 'FIXTURES = ["demo", "one-domain", "large", "agents"]'),
    ("C/api/server.js", 445, "function legacyFixture"),
    ("C/api/BACKEND.md", 496, "404 NOT_FOUND"),
    ("W", 90, "422 `NOT_SUPPORTED`"),
    ("W", 96, "api-storage.js"),
    ("W", 101, "Версии набора"),
    ("W", 102, "на месте"),
    ("api/PIN", 1, "commit=5c3d80f"),
    ("api/PIN", 4, "fixture_sha256"),
    ("api/pin_test.go", 92, "tests/fakengp/data/one-domain.json"),
    ("scripts/snapshot.sh", 27, "fixture_sha256"),
    ("docs/adr/015-external-unit-uid/015-external-unit-uid.md", 52, "extid.FromNGP"),
    ("docs/adr/015-external-unit-uid/015-external-unit-uid.md", 55, "UUID v5"),
]

def resolve(path):
    if path.startswith("C/"):
        return C / path[2:]
    if path.startswith("M/"):
        return ROOT / "tests/acceptance" / path[2:]
    if path.startswith("R/"):
        return ROOT / "docs/dev-notes/работа" / path[2:]
    if path == "W":
        return W
    return ROOT / path

for path, line, expected in ANCHORS:
    p = resolve(path)
    lines = p.read_text(encoding="utf-8").splitlines()
    if not (1 <= line <= len(lines)) or expected not in lines[line - 1]:
        errors.append(f"опора {path}:{line}: не найдено {expected!r}")

pattern = re.compile(r"(?P<path>(?:C|M|R)/[^\s`(),]+|W|api/(?:PIN|pin_test\.go)|scripts/snapshot\.sh|docs/[^\s`(),]+):(?P<a>\d+)(?:-(?P<b>\d+))?")
refs = []
for match in pattern.finditer(text):
    path = match.group("path")
    a, b = int(match.group("a")), int(match.group("b") or match.group("a"))
    refs.append((path, a, b))
    p = resolve(path)
    if not p.is_file():
        errors.append(f"ссылка {path}:{a}-{b}: файла нет")
        continue
    lines = p.read_text(encoding="utf-8").splitlines()
    if a < 1 or b < a or b > len(lines):
        errors.append(f"ссылка {path}:{a}-{b}: вне файла ({len(lines)} строк)")

passed = (ROOT / "tests/acceptance/passed-1.3.txt").read_text(encoding="utf-8").splitlines()
rows = {}
for line in text.splitlines():
    m = re.match(r"\| (\d+) \| `([^`]+)` \| `([^`]+)` \|", line)
    if m:
        rows[int(m.group(1))] = {"name": m.group(2), "source": m.group(3), "line": line}
if [rows.get(i, {}).get("name") for i in range(1, 44)] != passed:
    errors.append("таблица: 43 полных имени не совпали с passed-1.3.txt")
for n in (8, 9, 15, 16, 34):
    if n not in rows or "fixturePatch" not in rows[n]["line"]:
        errors.append(f"строка {n}: не отмечен fixturePatch")
if "actAs" not in rows.get(33, {}).get("line", ""):
    errors.append("строка 33: не отмечен actAs")
for n in (23, 39):
    if "удаление набора" not in rows.get(n, {}).get("line", ""):
        errors.append(f"строка {n}: не отмечено удаление набора")
if len(rows) != 43:
    errors.append(f"таблица: {len(rows)} строк вместо 43")

report = (ROOT / "docs/dev-notes/работа/simulate_caps.stand-c.out.txt").read_text(encoding="utf-8")
m = re.search(r"# строк PASS (\d+), FAIL (\d+), SKIP (\d+)", report)
report_counts = tuple(map(int, m.groups())) if m else None
if report_counts != (151, 1, 342):
    errors.append(f"эталон: {report_counts} вместо (151, 1, 342)")
fx = json.loads((ROOT / "tests/fakengp/data/one-domain.json").read_text(encoding="utf-8"))
fixture_counts = (len(fx["units"]), len(fx["kinds"]), len(fx["profiles"]))
if fixture_counts != (342, 19, 19):
    errors.append(f"набор: {fixture_counts} вместо (342, 19, 19)")

for path, a, b in refs:
    print(f"REF {path}:{a}-{b}")
print(f"ИТОГ опор={len(ANCHORS)} ссылок={len(refs)} строк_таблицы={len(rows)} fixturePatch=5 actAs=1 несколько_серверов=1 удаление_набора=2 эталон={report_counts} набор={fixture_counts} расхождений={len(errors)}")
for error in errors:
    print(f"FAIL {error}")
raise SystemExit(bool(errors))
