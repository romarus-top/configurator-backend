#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/контракт-пин-599fce7.md."""
import re
import subprocess
from pathlib import Path

NOTE = Path("docs/dev-notes/контракт-пин-599fce7.md")
C = "../consolem"
OLD = "5c3d80f"
NEW = "599fce7"
errors = []
cache = {}


def lines(rev, path):
    key = rev, path
    if key not in cache:
        result = subprocess.run(["git", "-C", C, "show", f"{rev}:{path}"], capture_output=True, text=True)
        if result.returncode:
            errors.append(f"нет файла {rev}:{path}")
            cache[key] = []
        else:
            cache[key] = result.stdout.split("\n")
    return cache[key]


ANCHORS = [
    (OLD, "api/openapi.json", 6232, '"operationId": "deleteUnit"'),
    (NEW, "api/openapi.json", 6246, '"operationId": "deleteUnit"'),
    (NEW, "api/openapi.json", 8599, '"serverId"'),
    (NEW, "api/openapi.json", 8608, '"userId"'),
    (NEW, "api/openapi.json", 19007, '"nameSchema"'),
    (NEW, "api/openapi.json", 19045, '"deleteOptions"'),
    (NEW, "api/openapi.json", 11793, '"LAST_VOLUME"'),
    (NEW, "api/openapi.json", 10931, '"templateVars"'),
    (NEW, "api/BACKEND.md", 165, "Удаление с файлами записей"),
    (NEW, "api/BACKEND.md", 286, "Папку с подпапками переносят"),
    (NEW, "api/BACKEND.md", 461, "Свой вид системы берёт из профиля то, что у него есть"),
    (NEW, "api/BACKEND.md", 563, "Origin: null"),
    (NEW, "tests/api-domains.js", 70, "nameSchema.maxLength 100"),
    (NEW, "tests/api-domains.js", 167, "Me.serverId"),
    (NEW, "tests/api-units.js", 1236, "Параметры удаления (0.44.0)"),
    (NEW, "tests/api-read.js", 68, "Текущий администратор и часы сервера"),
    (NEW, "tests/api-devices.js", 423, "Адрес RTSP у потока"),
    (NEW, "tests/api-devices.js", 427, "own.properties.rtspUrl"),
    (NEW, "tests/harness.js", 512, "subscribeForTest"),
    (NEW, "index.html", 4774, "function canWrite"),
    (NEW, "index.html", 38852, "function formatVolume"),
    (NEW, "index.html", 43144, "function opFollow"),
    (NEW, "index.html", 45613, "opWait.get"),
    (NEW, "index.html", 9919, "function cardFldVal"),
    (OLD, "api/BACKEND.md", 242, "status.observed.stateSummary"),
]


def anchor_checks():
    for rev, path, number, expected in ANCHORS:
        data = lines(rev, path)
        actual = data[number - 1] if number <= len(data) else "<вне файла>"
        if expected not in actual:
            errors.append(f"опора {rev}:{path}:{number}: нет {expected!r} в {actual!r}")
        else:
            print(f"ANCHOR {rev}:{path}:{number}: {actual.strip()}")


def link_checks(text):
    pattern = re.compile(r"\b([CO])/([A-Za-z0-9_./-]+\.(?:js|json|md|html)):(\d+)(?:-(\d+))?")
    links = list(pattern.finditer(text))
    for match in links:
        prefix, path, first, last = match.groups()
        rev = OLD if prefix == "O" else NEW
        data = lines(rev, path)
        a, b = int(first), int(last or first)
        if a < 1 or b < a or b > len(data):
            errors.append(f"ссылка вне файла: {match.group(0)}")
            continue
        print(f"LINK {match.group(0)} => {data[a - 1].strip()}")
    return len(links)


def require_file(path, expected):
    text = Path(path).read_text(encoding="utf-8")
    for value in expected:
        if value not in text:
            errors.append(f"{path}: нет строки {value!r}")


def main():
    text = NOTE.read_text(encoding="utf-8")
    anchor_checks()
    ref_count = link_checks(text)

    require_file("docs/dev-notes/работа/contract_pin_599fce7_diff.out.txt", [
        "VERSION 5c3d80f=0.35.0 599fce7=0.47.0",
        "COUNTS operations 138->142 schemas 210->216",
        "OPERATIONS added=4 removed=0 moved=0",
        "SCHEMAS added=6 removed=0",
        "SCHEMAS changed=19",
        "FIXTURE units 342->343 added=1 removed=0 changed=84",
        "PROFILES count 19->27 added=8 removed=0",
    ])
    require_file("docs/dev-notes/работа/contract_pin_599fce7_tests.out.txt", [
        "TEST_COUNTS old=507 new=605 added=98 removed=0",
        "MANIFEST entries=359 unique=133",
        "MANIFEST lost=0",
        "MANIFEST changed_bodies=0",
        "REPORT added=98 removed=0 transitions=1",
        "REPORT added_statuses={'FAIL': 2, 'PASS': 30, 'SKIP': 66}",
    ])
    require_file("docs/dev-notes/работа/contract_pin_599fce7_requests.out.txt", [
        "REQUESTS ours=15",
        "REQUESTS transferred=14 responses=0 changed_files=0 not_transferred=1",
        "REQUESTS readme_ngp_rows=14 new=14",
    ])
    require_file("docs/dev-notes/работа/contract_pin_599fce7_refs.out.txt", [
        "SUMMARY refs=356 moved=164 same_ambiguous=26 unresolved=0 stale_already=0 manual=28 unchanged=138",
        "SUMMARY by_root api=96, docs/adr=40, docs/dev-notes=37, internal=73, tests=110",
    ])
    require_file("docs/dev-notes/работа/simulate_caps.p13-s2.599fce7.out.txt", [
        "# строк PASS 181, FAIL 4, SKIP 407",
    ])

    tests_output = Path("docs/dev-notes/работа/contract_pin_599fce7_tests.out.txt").read_text(encoding="utf-8")
    new_tests = re.findall(r"^  NEW\t(?:PASS|FAIL|SKIP)\t([^\t]+)\t", tests_output, re.M)
    if len(new_tests) != 98:
        errors.append(f"новых тестов в выводе {len(new_tests)}, ожидалось 98")
    for title in new_tests:
        if title not in text:
            errors.append(f"новый тест не перечислен в заметке: {title}")

    caps = Path("internal/caps/caps.go").read_text(encoding="utf-8")
    block = re.search(r"var Declared = \[\]string\{(.*?)\n\}", caps, re.S).group(1)
    operations = re.findall(r'"([A-Za-z]+)"', block)
    if len(operations) != 27:
        errors.append(f"операций Declared {len(operations)}, ожидалось 27")
    for operation in operations:
        if f"`{operation}`" not in text:
            errors.append(f"операция не разобрана: {operation}")

    requests = sorted(Path("api/requests").glob("*-ngp-*-request.md"))
    if len(requests) != 15:
        errors.append(f"запросов ngp {len(requests)}, ожидалось 15")
    for request in requests:
        stamp = request.name.split("-", 4)[3]
        if stamp not in text:
            errors.append(f"запрос не разобран: {request.name}")

    forbidden = re.findall(r"\b(?:осуществляется|в целях|данный|настоящий|в рамках|функционал|оптимизация)\b", text, re.I)
    if forbidden:
        errors.append(f"канцелярит: {forbidden}")

    print(f"SUMMARY anchors={len(ANCHORS)} links={ref_count} new_tests={len(new_tests)} operations={len(operations)} requests={len(requests)} mismatches={len(errors)}")
    for error in errors:
        print(f"ERROR {error}")
    raise SystemExit(bool(errors))


if __name__ == "__main__":
    main()
