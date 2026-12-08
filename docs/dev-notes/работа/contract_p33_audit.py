#!/usr/bin/env python3
"""Проверяет опоры, ссылки, количества и каталог заметки контракта 3.3."""
import csv
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/контракт-3.3-правила.md"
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
    ("W/simulate_caps.p32-caps.599fce7.out.txt:3", "PASS 230, FAIL 8, SKIP 354"),
    ("W/simulate_caps.p33-s1.out.txt:1", "ruleFeatures=[]"),
    ("W/simulate_caps.p33-s1.out.txt:3", "PASS 233, FAIL 9, SKIP 350"),
    ("W/simulate_caps.p33-s2.out.txt:3", "PASS 259, FAIL 9, SKIP 324"),
    ("W/simulate_caps.p33-s3.out.txt:3", "PASS 271, FAIL 11, SKIP 310"),
    ("W/simulate_caps.p33-s4.out.txt:3", "PASS 274, FAIL 11, SKIP 307"),
    ("W/simulate_caps.p33-s5-whenAny.out.txt:1", "ruleFeatures=['whenAny']"),
    ("W/simulate_caps.p33-s5-whenAny.out.txt:3", "PASS 274, FAIL 10, SKIP 308"),
    ("W/simulate_caps.p33-s5-condAny.out.txt:1", "ruleFeatures=['condAny']"),
    ("W/simulate_caps.p33-s5-condAny.out.txt:3", "PASS 275, FAIL 10, SKIP 307"),
    ("W/simulate_caps.p33-s5-every.out.txt:1", "ruleFeatures=['every']"),
    ("W/simulate_caps.p33-s5-every.out.txt:3", "PASS 274, FAIL 11, SKIP 307"),
    ("W/simulate_caps.p33-s5.out.txt:1", "ruleFeatures=['whenAny', 'condAny', 'every']"),
    ("W/simulate_caps.p33-s5.out.txt:3", "PASS 276, FAIL 8, SKIP 308"),
    ("W/simulate_caps.p33-s5.out.txt:432", "SKIP"),
    ("W/simulate_caps.p33-s5.out.txt:433", "PASS"),
    ("W/simulate_caps.p33-s5.out.txt:444", "PASS"),
    ("W/contract_p33_inventory.out.txt:10", "PARSED tests=577"),
    ("W/contract_p33_inventory.out.txt:12", "NEW_PASS base->s1: total=3"),
    ("W/contract_p33_inventory.out.txt:27", "NEW_PASS s1->s2: total=26"),
    ("W/contract_p33_inventory.out.txt:108", "NEW_PASS s2->s3: total=12"),
    ("W/contract_p33_inventory.out.txt:153", "NEW_PASS s3->s4: total=3"),
    ("W/contract_p33_inventory.out.txt:165", "NEW_PASS s4->s5-whenAny: total=0"),
    ("W/contract_p33_inventory.out.txt:168", "NEW_PASS s4->s5-condAny: total=1"),
    ("W/contract_p33_inventory.out.txt:174", "NEW_PASS s4->s5-every: total=0"),
    ("W/contract_p33_inventory.out.txt:540", "TARGET total=120"),
    ("W/contract_p33_inventory.out.txt:543", "TARGET fires=37 scheduleModes=24"),
    ("W/contract_p33_inventory.out.txt:545", "DEFERRED_FIRES total=35"),
    ("W/contract_p33_inventory.out.txt:652", "DEFERRED_SCHEDULE_MODES total=21"),
    ("W/contract_p33_inventory.out.txt:836", "rules=7"),
    ("W/contract_p33_inventory.out.txt:837", "ruleVersions=4"),
    ("W/contract_p33_inventory.out.txt:838", "ruleFires=4"),
    ("W/contract_p33_inventory.out.txt:839", "schedules=10"),
    ("W/contract_p33_inventory.out.txt:840", "dayGroups=3"),
    ("W/contract_p33_inventory.out.txt:841", "modes=4"),
    ("W/contract_p33_inventory.out.txt:842", "maintenanceWindows=1"),
    ("W/contract_p33_inventory.out.txt:851", 'reference.ruleFeatures=["whenAny", "condAny", "every"]'),
    ("W/contract_p33_catalog.out.txt:1", "rows=199"),
    ("W/contract_p33_catalog.out.txt:3", "USED rows=73 UNUSED rows=126"),
    ("tests/acceptance/manifest.yaml:1", "599fce7"),
    ("tests/acceptance/manifest.yaml:21", 'listRules: {prototype: "3.3"'),
    ("tests/acceptance/manifest.yaml:25", 'listRuleFires: {status: owner-pending'),
    ("tests/acceptance/manifest.yaml:70", 'deleteObjects: {prototype: "1.3"'),
    # A14 (2026-12-08): операции вопросов оператору — owner-pending по П-33-3.
    ("tests/acceptance/manifest.yaml:85", 'listRulePrompts: {status: owner-pending'),
    ("tests/acceptance/manifest.yaml:86", 'answerRulePrompt: {status: owner-pending'),
    ("tests/acceptance/manifest.yaml:1189", 'id: "3.2"'),
    ("tests/acceptance/manifest.yaml:1198", "unlockAccessUser"),
    ("tests/acceptance/manifest.yaml:1272", "Возможности системы"),
    ("tests/acceptance/manifest.yaml:1273", "Нет записи"),
    ("notes/14-работа/архитектура-и-решения.md:233", "3.3 Правила"),
    ("api/requests/2026-12-07-204606Z-ngp-rule-features-tests-request.md:1", "частичный"),
    ("C/api/openapi.json:808", '"operationId": "listRules"'),
    ("C/api/openapi.json:846", '"operationId": "createRule"'),
    ("C/api/openapi.json:895", '"operationId": "getRule"'),
    ("C/api/openapi.json:940", '"operationId": "putRule"'),
    ("C/api/openapi.json:1018", '"operationId": "listRuleFires"'),
    ("C/api/openapi.json:1101", '"operationId": "updateRules"'),
    ("C/api/openapi.json:1142", '"operationId": "reorderRules"'),
    ("C/api/openapi.json:1200", '"operationId": "testRule"'),
    ("C/api/openapi.json:1244", '"operationId": "runRule"'),
    ("C/api/openapi.json:1299", '"operationId": "listRuleVersions"'),
    ("C/api/openapi.json:1352", '"operationId": "retryRuleFire"'),
    ("C/api/openapi.json:3756", '"operationId": "deleteObjects"'),
    ("C/api/openapi.json:4541", '"operationId": "listRulePrompts"'),
    ("C/api/openapi.json:4581", '"operationId": "answerRulePrompt"'),
    ("C/api/openapi.json:8628", '"RuleTrigger"'),
    ("C/api/openapi.json:8697", '"RuleAction"'),
    ("C/api/openapi.json:8928", '"Rule"'),
    ("C/api/openapi.json:10839", '"ruleFeatures"'),
    ("C/api/openapi.json:10931", '"templateVars"'),
    ("C/api/openapi.json:11133", '"prompt.opened"'),
    ("C/api/openapi.json:11134", '"prompt.closed"'),
    ("C/api/openapi.json:12482", '"RuleTarget"'),
    ("C/api/openapi.json:12535", '"RuleCondition"'),
    ("C/api/openapi.json:12577", '"RuleWait"'),
    ("C/api/openapi.json:12599", '"RuleWaitEvent"'),
    ("C/api/openapi.json:12639", '"RuleAsk"'),
    ("C/api/openapi.json:12696", '"RuleEscalate"'),
    ("C/api/openapi.json:12757", '"RuleStep"'),
    ("C/api/openapi.json:13236", '"RuleVersion"'),
    ("C/api/openapi.json:13284", '"RulesUpdateRequest"'),
    ("C/api/openapi.json:13415", '"RulesReorderRequest"'),
    ("C/api/openapi.json:13465", '"RuleTestRequest"'),
    ("C/api/openapi.json:15743", '"RulePrompt"'),
    ("C/api/openapi.json:15818", '"RulePromptAnswer"'),
    ("C/api/openapi.json:18770", '"ruleAction"'),
    ("C/api/openapi.json:18792", '"EventDescriptor"'),
    ("C/api/openapi.json:19951", '"RuleCheck"'),
    ("C/api/openapi.json:20004", '"RuleAfter"'),
    ("C/api/openapi.json:20027", '"RuleAbort"'),
    ("C/api/BACKEND.md:107", "Версии и 412"),
    ("C/api/BACKEND.md:120", "Быстрые"),
    ("C/api/BACKEND.md:121", "Идемпотентность"),
    ("C/api/BACKEND.md:123", "Каждое изменение записи"),
    ("C/api/BACKEND.md:132", "объект в правилах"),
    ("C/api/BACKEND.md:133", "правило"),
    ("C/api/BACKEND.md:263", "Проверка правила"),
    ("C/api/BACKEND.md:264", "Запуск"),
    ("C/api/BACKEND.md:275", "История версий"),
    ("C/api/BACKEND.md:308", "ответ оператора"),
    ("C/api/BACKEND.md:313", "Пределы"),
    ("C/api/BACKEND.md:315", "Права при записи"),
    ("C/api/BACKEND.md:317", "Цепочка правила"),
    ("C/tests/api-read.js:16", "Чтение: каждая коллекция"),
    ("C/tests/api-read.js:47", "Чтение одной записи"),
    ("C/tests/api-read.js:58", "Нет записи"),
    ("C/tests/api-rules.js:25", "Правило: сохранить целиком"),
    ("C/tests/api-rules.js:36", "выключенное сохраняется"),
    ("C/tests/api-rules.js:51", "Правило: создать"),
    ("C/tests/api-rules.js:64", "Правила группой"),
    ("C/tests/api-rules.js:83", "Версия правила не возвращается"),
    ("C/tests/api-rules.js:105", "Отменить"),
    ("C/tests/api-rules.js:125", "Расписание «только здесь»"),
    ("C/tests/api-rules.js:139", "Порядок правил"),
    ("C/tests/api-rules.js:149", "Запустить сейчас"),
    ("C/tests/api-rules.js:164", "Пробный запуск"),
    ("C/tests/api-rules.js:182", "Повторить невыполненное"),
    ("C/tests/api-rules.js:197", "Удалили устройство"),
    ("C/tests/api-rules.js:293", "номер входа и выхода"),
    ("C/tests/api-automation.js:47", "включённое вне каталога"),
    ("C/tests/api-automation.js:63", "уже включённое вне каталога"),
    ("C/tests/api-automation.js:73", "способ запуска"),
    ("C/tests/api-automation.js:97", "событие и условие"),
    ("C/tests/api-automation.js:148", "control.notDeclared"),
    ("C/tests/api-automation.js:291", "состояние от сервера"),
    ("C/tests/api-automation.js:394", "автор отвечает"),
    ("C/tests/api-automation.js:450", "prompt.opened"),
    ("C/tests/api-automation.js:466", "первый ответ"),
    ("C/tests/api-automation.js:500", "чужая роль"),
    ("C/tests/api-automation.js:552", "Только журнал"),
    ("C/tests/api-automation.js:645", "запуск не переживает"),
    ("C/tests/api-automation.js:751", "whenLogic any"),
    ("C/tests/api-automation.js:783", "condLogic any"),
    ("C/tests/api-automation.js:832", "Шаг check"),
    ("C/tests/api-automation.js:1040", "reference.ruleFeatures"),
    ("C/tests/api-automation.js:1057", "control.noTarget"),
    ("C/tests/api-automation.js:1493", "Переменные шаблона"),
    ("C/tests/api-automation.js:1583", "Действия клиента и письма"),
    ("C/tests/api-webserver.js:180", "webcert.set"),
    ("C/tests/ui-rules.js:70", "Каталог"),
    ("C/tests/ui-rule-links.js:10", "перестанут работать"),
    ("C/index.html:8732", "ruleFireRun"),
    ("C/index.html:8797", 'id==="rules"'),
    ("C/index.html:9112", "ruleHistLoad"),
    ("C/index.html:9237", "firesLoad"),
    ("C/index.html:9322", 'can("listRules")'),
    ("C/index.html:9360", 'API.post("/rules/update"'),
    ("C/index.html:27326", "ruleFeat"),
    ("C/index.html:27371", "ruleOutOfCat"),
    ("C/index.html:27640", "ruleCatFromKinds"),
    ("C/index.html:28411", 'API.put(`/rules/${r.id}`'),
    ("C/index.html:29562", "/retry"),
    ("C/index.html:29679", 'API.post("/rules/test"'),
    ("C/index.html:29935", 'API.post("/rules/reorder"'),
    ("C/index.html:44770", 'can("listRulePrompts")'),
    ("C/index.html:44815", 'API.get("/rule-prompts")'),
    ("C/index.html:44866", "/answer"),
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
    match = re.match(r"((?:C|W)/[^:\s]+|(?:docs|tests|notes|prompts|api/requests)/[^:\s]+):(.+)$", chunk)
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

for phrase in ("осуществляется", "в целях", "данный", "настоящий", "в рамках", "функционал", "оптимизация"):
    found = len(re.findall(phrase, text, re.I))
    if found:
        bad += found
        print(f"ПЛОХО канцелярит {phrase!r}: {found}")

catalog = ROOT / "docs/dev-notes/работа/contract_p33_catalog.tsv"
with catalog.open(encoding="utf-8", newline="") as f:
    rows = list(csv.DictReader(f, delimiter="\t"))
if len(rows) != 199:
    bad += 1
    print(f"ПЛОХО строк TSV: {len(rows)}")
expected_fields = ["element", "schema", "value", "since", "declared", "undeclared", "tests"]
if list(rows[0]) != expected_fields:
    bad += 1
    print(f"ПЛОХО колонки TSV: {list(rows[0])}")
for i, row in enumerate(rows, 2):
    if any(row[k] is None or row[k] == "" for k in expected_fields):
        bad += 1
        print(f"ПЛОХО пустая ячейка TSV:{i}")

print(f"\nопор: {len(ANCHORS)}, ссылок: {total}, строк TSV: {len(rows)}, расхождений: {bad}")
sys.exit(1 if bad else 0)
