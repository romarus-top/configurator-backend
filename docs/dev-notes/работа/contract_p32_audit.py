#!/usr/bin/env python3
"""Проверяет опоры, все ссылки и ключевые количества заметки контракта 3.2."""
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/контракт-3.2-права.md"
text = NOTE.read_text(encoding="utf-8")
cache = {}
bad = 0


def lines_of(path):
    if path not in cache:
        if path.startswith("C/"):
            full = ROOT.parent / "consolem" / path[2:]
        elif path.startswith("W/"):
            full = ROOT / "docs/dev-notes/работа" / path[2:]
        elif path.startswith("B/"):
            full = ROOT.parent / "configurator-backend/.agent-runs/briefs" / path[2:]
        else:
            full = ROOT / path
        cache[path] = full.read_text(encoding="utf-8").splitlines() if full.is_file() else None
    return cache[path]


ANCHORS = [
    ("W/simulate_caps.p31-s5.out.txt:3", "PASS 210, FAIL 13, SKIP 369"),
    ("W/simulate_caps.p32-no-apply.out.txt:1", "getAccess"),
    ("W/simulate_caps.p32-no-apply.out.txt:3", "PASS 212, FAIL 16, SKIP 364"),
    ("W/simulate_caps.p32-with-apply.out.txt:1", "applyAccess"),
    ("W/simulate_caps.p32-with-apply.out.txt:3", "PASS 229, FAIL 16, SKIP 347"),
    ("W/simulate_caps.p32-no-apply.out.txt:599", "POST /access/catalogs/{catalogId}/sync"),
    ("W/contract_p32_inventory.out.txt:4", "PARSED tests=577"),
    ("W/contract_p32_inventory.out.txt:172", "MAIN total=55"),
    ("W/contract_p32_inventory.out.txt:174", "MAIN login=11"),
    ("W/contract_p32_inventory.out.txt:175", '"FAIL": 5, "PASS": 12, "SKIP": 38'),
    ("W/contract_p32_inventory.out.txt:176", '"FAIL": 5, "PASS": 29, "SKIP": 21'),
    ("W/contract_p32_inventory.out.txt:257", "ROLE_TESTS total=26"),
    ("W/contract_p32_inventory.out.txt:261", "access.roles=9"),
    ("W/contract_p32_inventory.out.txt:262", "access.users=387"),
    ("W/contract_p32_inventory.out.txt:263", "access.groups=9"),
    ("W/contract_p32_inventory.out.txt:264", "access.catalogs=0"),
    ("W/contract_p32_inventory.out.txt:265", "access.history=70"),
    ("W/contract_p32_inventory.out.txt:266", "access.cellHistory=0"),
    ("W/contract_p32_inventory.out.txt:267", "access.streamGrants=0 streamAccounts=2"),
    ("W/contract_p32_inventory.out.txt:272", "Чтение модели: ops=4 tests=22"),
    ("W/contract_p32_inventory.out.txt:273", "История: ops=2 tests=2"),
    ("W/contract_p32_inventory.out.txt:274", "Каталоги: ops=1 tests=2"),
    ("W/contract_p32_inventory.out.txt:275", "applyAccess: ops=1 tests=19"),
    ("W/contract_p32_inventory.out.txt:276", "Политика и блокировка: ops=3 tests=7"),
    ("W/contract_p32_inventory.out.txt:277", "Без applyAccess: newOps=7 testsNoApply=36 excludedApply=19"),
    ("W/contract_p32_tables.out.txt:91", '"mainLogin": 11, "rolesLogin": 25'),
    ("tests/acceptance/manifest.yaml:51", 'getAccess: {prototype: "3.2"'),
    ("tests/acceptance/manifest.yaml:71", 'applyAccess: {status: owner-pending'),
    ("tests/acceptance/manifest.yaml:72", 'syncCatalog: {prototype: "3.2"'),
    ("tests/acceptance/manifest.yaml:89", 'listAccessUsers: {prototype: "3.2"'),
    ("tests/acceptance/manifest.yaml:93", 'listRoleObjects: {prototype: "3.2"'),
    ("tests/acceptance/manifest.yaml:144", 'getAccessPolicy: {status: owner-pending'),
    ("tests/acceptance/manifest.yaml:146", 'unlockAccessUser: {status: owner-pending'),
    ("tests/acceptance/manifest.yaml:592", "Папки ведёт только «Администратор»"),
    ("tests/acceptance/manifest.yaml:602", "Перенос папки ведёт только «Администратор»"),
    ("tests/acceptance/manifest.yaml:984", "stopDiscovery, listLicenses"),
    ("notes/14-архитектура-и-решения.md:115", "applyAccess"),
    ("notes/13-проверка-документа-11-и-сравнение-с-10.md:328", "Права и пользователи"),
    ("notes/13-проверка-документа-11-и-сравнение-с-10.md:569", "T-12"),
    ("docs/dev-notes/противоречия.md:31", "П-10"),
    ("docs/dev-notes/заглушки.md:33", "actor"),
    ("docs/dev-notes/журнал-исполнителей/2026-11.md:1294", "роли пользователей"),
    ("B/ngp-p32.md:7", "Атомарность пакета"),
    ("B/ngp-p32.md:10", "Н-136"),
    ("B/ngp-p32.md:12", "Н-138"),
    ("B/ngp-p32.md:18", "Н-141"),
    ("B/ngp-p32.md:19", "Н-142"),
    ("B/ngp-p32.md:20", "Н-143"),
    ("C/tests/harness.js:104", "actAs"),
    ("C/tests/harness.js:109", 'raw("POST", "/test/reset"'),
    ("C/tests/harness.js:146", "Права целиком"),
    ("C/tests/harness.js:149", '["users", "groups", "history", "cell-history"]'),
    ("C/tests/api-access.js:50", "Права: применить черновик"),
    ("C/tests/api-access.js:69", "dryRun"),
    ("C/tests/api-access.js:78", "повторы имён и логинов"),
    ("C/tests/api-access.js:94", "защита от самоблокировки"),
    ("C/tests/api-access.js:110", "Встроенная роль"),
    ("C/tests/api-access.js:163", "Справочник: joins"),
    ("C/tests/api-access.js:169", "Пароль: новый пользователь"),
    ("C/tests/api-access.js:214", "Управляющий: ведёт пользователей"),
    ("C/tests/api-access.js:232", "ничего не записано"),
    ("C/tests/api-access.js:250", "PASSWORD_NOT_ADMIN"),
    ("C/tests/api-access.js:274", "Почта: администратор"),
    ("C/tests/api-access.js:286", "Без функции"),
    ("C/tests/api-access.js:300", "Папки ведёт только"),
    ("C/tests/api-access.js:323", "Перенос папки ведёт"),
    ("C/tests/api-access.js:335", "Учётки потоков: доступ"),
    ("C/tests/api-access.js:366", "без возможности непустой список"),
    ("C/tests/api-access.js:376", "Права: без версии"),
    ("C/tests/api-access.js:382", "Каталог: состояние синхронизации"),
    ("C/tests/api-access.js:391", "Части прав: возможности нет"),
    ("C/tests/api-access.js:434", "Справочник: уровень, класс"),
    ("C/tests/api-access.js:471", "Роль: kindAccess"),
    ("C/tests/api-access.js:489", "Команда объекта: право"),
    ("C/tests/api-access.js:513", "PTZ — как в базе"),
    ("C/tests/api-access.js:531", "Синхронизация каталога"),
    ("C/tests/api-access.js:553", "Учётки потоков: создать"),
    ("C/tests/api-access.js:571", "Роль на весь домен"),
    ("C/tests/api-access.js:574", "refuseClusters"),
    ("C/tests/api-access.js:604", "Политика паролей (0.46.0)"),
    ("C/tests/api-access.js:634", "Политика паролей (0.47.0)"),
    ("C/tests/api-access.js:656", "повтор пароля"),
    ("C/tests/api-access.js:678", "Требования к логину"),
    ("C/tests/api-access.js:717", "Блокировка (0.46.0"),
    ("C/tests/api-access.js:754", "Блокировка (0.47.0"),
    ("C/tests/api-pages.js:29", "Страницы: каждый перечень"),
    ("C/tests/api-pages.js:525", "Права: снимок без людей"),
    ("C/tests/api-pages.js:600", "без admin домена"),
    ("C/tests/api-read.js:34", "capabilities.sections"),
    ("C/tests/api-read.js:68", "Текущий администратор"),
    ("C/tests/api-read.js:161", "Возможности системы"),
    ("C/tests/api-read.js:204", "Права, опции, лицензии"),
    ("C/tests/api-read.js:255", "Стенд: роль в fixturePatch"),
    ("C/tests/api-read.js:263", "Стенд: actAs"),
    ("C/tests/api-domains.js:167", "ownConfig"),
    ("C/tests/api-domains.js:703", "маска приватности"),
    ("C/tests/api-automation.js:418", "роль запуска ограничивает"),
    ("C/api/openapi.json:97", '"operationId": "getMe"'),
    ("C/api/openapi.json:2351", '"operationId": "getAccess"'),
    ("C/api/openapi.json:3798", '"operationId": "applyAccess"'),
    ("C/api/openapi.json:3803", "Пакет, который меняет назначения"),
    ("C/api/openapi.json:3856", '"operationId": "syncCatalog"'),
    ("C/api/openapi.json:4799", '"operationId": "listAccessUsers"'),
    ("C/api/openapi.json:4882", '"operationId": "listAccessGroups"'),
    ("C/api/openapi.json:4965", '"operationId": "listAccessHistory"'),
    ("C/api/openapi.json:5048", '"operationId": "listAccessCellHistory"'),
    ("C/api/openapi.json:5131", '"operationId": "listRoleObjects"'),
    ("C/api/openapi.json:8354", '"operationId": "getAccessPolicy"'),
    ("C/api/openapi.json:8385", '"operationId": "patchAccessPolicy"'),
    ("C/api/openapi.json:8451", '"operationId": "unlockAccessUser"'),
    ("C/api/openapi.json:9612", '"RoleGlobal"'),
    ("C/api/openapi.json:9745", "macro:<id правила>"),
    ("C/api/openapi.json:9913", '"UserGroup"'),
    ("C/api/openapi.json:10041", '"Catalog"'),
    ("C/api/openapi.json:10222", '"Access"'),
    ("C/api/openapi.json:11030", "accessCatalogs"),
    ("C/api/openapi.json:11037", "streamGrants"),
    ("C/api/openapi.json:12360", '"AccessApplyRequest"'),
    ("C/api/openapi.json:12405", '"AccessApplyResult"'),
    ("C/api/openapi.json:12430", "отказ одного не откатывает прочие"),
    ("C/api/openapi.json:16353", '"AccessChange"'),
    ("C/api/openapi.json:16366", '"role"'),
    ("C/api/openapi.json:16371", '"streamGrants"'),
    ("C/api/openapi.json:20907", '"AccessPolicy"'),
    ("C/api/openapi.json:8577", '"Me"'),
    ("C/api/BACKEND.md:120", "один снимок и одна версия"),
    ("C/api/BACKEND.md:287", "POST /access/apply"),
    ("C/api/BACKEND.md:307", "Люди, группы и сами роли пишутся одной записью"),
    ("C/api/openapi.json:12369", "Люди, группы и сами роли пишутся одной записью"),
    ("C/api/server.js:2297", "r.global, r.folderAccess, r.objectAccess"),
    ("C/api/server.js:2301", "stand.refuseClusters"),
    ("C/api/server.js:2312", 'code: "SERVER_OFFLINE"'),
    ("C/api/server.js:5313", "Пароль — только на запись"),
    ("C/api/server.js:5351", "next.users.forEach"),
    ("C/api/server.js:6117", '"/test/reset"'),
    ("C/api/server.js:6173", '"/test/events"'),
    ("C/api/server.js:2375", "field: key"),
    ("C/api/server.js:2394", '"roleIds"'),
    ("C/api/server.js:2400", '"memberIds"'),
    ("C/api/server.js:2162", "g.rolesUntil"),
    ("C/api/server.js:2144", 'no("catalogs"'),
    ("C/api/server.js:2332", 'field: "changes"'),
    ("C/tests/api-access.js:464", "const asRole"),
    ("C/tests/api-access.js:468", "fixturePatch"),
    ("C/api/server.js:2271", "Снимок: версия"),
    ("C/api/server.js:2599", "function tick"),
    ("C/api/server.js:5296", '"/access/apply"'),
    ("C/api/server.js:5299", "VERSION_MISMATCH"),
    ("C/api/server.js:5328", "accessProblem(next)"),
    ("C/api/server.js:5345", "body.dryRun"),
    ("C/api/server.js:5360", "Object.assign(a, next"),
    ("C/api/server.js:5367", "applied: true"),
    ("C/api/server.js:5438", '"/access/catalogs/{id}/sync"'),
    ("C/api/server.js:5800", '["GET", "/access"'),
    ("C/api/server.js:5802", '["GET", "/access/users"'),
    ("C/api/server.js:5806", '["GET", "/access/groups"'),
    ("C/api/server.js:5809", '["GET", "/access/roles/{id}/objects"'),
    ("C/api/fixtures/one-domain.json:26362", '"access": {'),
    ("C/api/fixtures/one-domain.json:33750", '"catalogs": []'),
    ("C/api/fixtures/one-domain.json:33751", '"history": ['),
    ("C/api/fixtures/one-domain.json:34264", '"id": "e0000070'),
    ("C/api/fixtures/one-domain.json:34271", '"cellHistory": []'),
    ("C/api/fixtures/one-domain.json:35530", '"streamAccounts": ['),
    ("C/api/fixtures/one-domain.json:35532", '"name": "videowall"'),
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
    match = re.match(r"((?:C|W|B)/[^:\s]+|(?:docs|tests|notes|prompts)/[^:\s]+):(.+)$", chunk)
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
            print(f"ok {path}:{first}{'-' + str(last) if last != first else ''} | {lines[first - 1].strip()[:110]}".rstrip())

markers = re.findall(r"<!-- [A-Z_]+ -->", text)
if markers:
    bad += len(markers)
    print("ПЛОХО незаполненные маркеры: " + ", ".join(markers))

spec = json.loads((ROOT.parent / "consolem/api/openapi.json").read_text(encoding="utf-8"))
kinds = spec["components"]["schemas"]["AccessChange"]["properties"]["kind"]["enum"]
if kinds != ["role", "user", "group", "catalog", "roleObject", "streamGrants"]:
    bad += 1
    print(f"ПЛОХО enum AccessChange.kind: {kinds}")

server_lines = lines_of("C/api/server.js")
apply_slice = "\n".join(server_lines[2072:2411] + server_lines[5293:5368])
stand_refs = sorted(set(re.findall(r"stand\.([A-Za-z0-9_]+)", apply_slice)))
if stand_refs != ["refuseClusters"]:
    bad += 1
    print(f"ПЛОХО stand.* в applyAccess: {stand_refs}")
if "fail-next" in apply_slice:
    bad += 1
    print("ПЛОХО в applyAccess найден fail-next")

print(f"\nопор: {len(ANCHORS)}, ссылок: {total}, расхождений: {bad}")
sys.exit(1 if bad else 0)
