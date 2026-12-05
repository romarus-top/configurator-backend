#!/usr/bin/env python3
"""Проверяет опоры и все ссылки путь:строка заметки контракта 3.1."""
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/контракт-3.1-домены-и-поиск.md"
text = NOTE.read_text(encoding="utf-8")
cache = {}
bad = 0


def lines_of(path):
    if path not in cache:
        if path.startswith("C/"):
            full = ROOT.parent / "consolem" / path[2:]
        elif path.startswith("W/"):
            full = ROOT / "docs/dev-notes/работа" / path[2:]
        else:
            full = ROOT / path
        cache[path] = full.read_text(encoding="utf-8").splitlines() if full.is_file() else None
    return cache[path]


ANCHORS = [
    ("W/simulate_caps.p31-s1.out.txt:3", "PASS 205, FAIL 6, SKIP 381"),
    ("W/simulate_caps.p31-s2.out.txt:3", "PASS 207, FAIL 6, SKIP 379"),
    ("W/simulate_caps.p31-s3.out.txt:3", "PASS 211, FAIL 11, SKIP 370"),
    ("W/simulate_caps.p31-s4.out.txt:3", "PASS 211, FAIL 11, SKIP 370"),
    ("W/simulate_caps.p31-s5.out.txt:3", "PASS 210, FAIL 13, SKIP 369"),
    ("tests/acceptance/manifest.yaml:751", "getExportFileLink"),
    ("C/tests/harness.js:273", 'n.startsWith("cap:")'),
    ("C/tests/harness.js:284", 'n.startsWith("prop:")'),
    ("C/tests/layers.js:40", "kindsBody.profiles"),
    ("C/api/server.js:6797", "NO_ROUTE"),
    ("C/api/fixtures/one-domain.json:32", '"rename"'),
    ("C/api/fixtures/one-domain.json:14586", '"id": "vms.discovery/1"'),
    ("C/api/fixtures/one-domain.json:26360", '"network": []'),
    ("C/api/fixtures/one-domain.json:26361", '"discovery": []'),
    ("C/api/fixtures/one-domain.json:34291", '"licenses": []'),
    ("C/api/fixtures/one-domain.json:34292", '"licenseKeys": []'),
    ("C/tests/api-read.js:155", "ipScanMax"),
    ("C/tests/api-read.js:237", "последний итог домена"),
    ("C/tests/api-pages.js:546", "страницы у candidates"),
    ("C/tests/api-devices.js:123", "Добавить из найденного"),
    ("C/tests/api-devices.js:202", "Поиск в сети: найденное"),
    ("C/tests/api-devices.js:228", "сервер и категория"),
    ("C/tests/api-domains.js:59", "Домен: создать"),
    ("C/tests/api-domains.js:88", "Домен: переименовать"),
    ("C/tests/api-domains.js:117", "Домен: удалить с переносом"),
    ("C/tests/api-domains.js:140", "последний — 409 LAST_DOMAIN"),
    ("C/tests/api-domains.js:211", "Серверы: опрос адресов"),
    ("C/tests/api-domains.js:230", "Серверы: завести по адресу"),
    ("C/tests/api-domains.js:475", "Лицензии 0.20.0: ключи"),
    ("C/tests/api-domains.js:512", "license.changed"),
    ("C/tests/api-domains.js:575", "Версии и состояние сервера"),
    ("C/tests/api-domains.js:597", "Уровень журнала сервера"),
    ("C/tests/api-domains.js:656", "Лицензии детекторов"),
    ("C/tests/api-domains.js:675", "Лицензия Tag&Track Pro"),
    ("C/tests/api-cluster.js:92", "Правка при молчащем сервере"),
    ("C/api/openapi.json:640", '"operationId": "getDiscovery"'),
    ("C/api/openapi.json:704", '"operationId": "startDiscovery"'),
    ("C/api/openapi.json:761", '"operationId": "stopDiscovery"'),
    ("C/api/openapi.json:2479", '"operationId": "listLicenses"'),
    ("C/api/openapi.json:9507", '"idle"'),
    ("C/api/openapi.json:9547", '"ipScanMax"'),
    ("C/api/openapi.json:9582", '"DiscoveryStart"'),
    ("C/api/openapi.json:10329", '"License"'),
    ("C/api/openapi.json:20566", '"LicenseKeyDomain"'),
    ("C/api/openapi.json:20590", '"observedAt"'),
    ("C/api/openapi.json:11152", "discovery.progress"),
    ("C/api/openapi.json:11153", "discovery.finished"),
    ("C/api/openapi.json:11163", "license.changed"),
    ("C/index.html:37885", "API.del"),
    ("C/index.html:8784", "listLicenses"),
    ("C/index.html:27078", "Версии сервера"),
    ("C/index.html:27141", "на сервер ничего не уходит"),
    ("C/index.html:36316", "Лицензии по ключам"),
]

print("ОПОРЫ")
for ref, expected in ANCHORS:
    match = re.match(r"(.+):(\d+)$", ref)
    path, number = match.group(1), int(match.group(2))
    lines = lines_of(path)
    ok = lines is not None and number <= len(lines) and expected in lines[number - 1]
    if not ok:
        bad += 1
        print(f"ПЛОХО {ref}: ждали {expected!r}")
    else:
        print(f"ok {ref} | {expected}")

print("\nССЫЛКИ")
total = 0
last_path = None
scan_text = re.sub(r"```.*?```", "", text, flags=re.S)
for chunk in re.findall(r"`([^`]+)`", scan_text):
    match = re.match(r"((?:C|W)/[^:\s]+|(?:docs|tests|prompts)/[^:\s]+):(.+)$", chunk)
    if match:
        path, rest = match.groups()
        last_path = path
    elif last_path and re.match(r"^:\d", chunk):
        path, rest = last_path, chunk[1:]
    else:
        continue
    lines = lines_of(path)
    for found in re.finditer(r"(\d+)(?:-(\d+))?", rest):
        first, last = int(found.group(1)), int(found.group(2) or found.group(1))
        total += 1
        if lines is None or first < 1 or last < first or last > len(lines):
            bad += 1
            print(f"ПЛОХО {path}:{first}-{last} (строк: {None if lines is None else len(lines)})")
        else:
            print(f"ok {path}:{first}{'-' + str(last) if last != first else ''} | {lines[first - 1].strip()[:110]}")

markers = re.findall(r"<!-- [A-Z_]+ -->", text)
if markers:
    bad += len(markers)
    print("ПЛОХО незаполненные маркеры: " + ", ".join(markers))
print(f"\nопор: {len(ANCHORS)}, ссылок: {total}, расхождений: {bad}")
sys.exit(1 if bad else 0)
