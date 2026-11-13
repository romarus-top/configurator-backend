#!/usr/bin/env python3
import json
import re
from collections import Counter
from pathlib import Path
from project_data import OPERATIONS
from design_data import OBSTACLES, NATIVE_CHANGES, OPENAPI_ALTERNATIVES, OPEN_QUESTIONS, STAGES, OPERATION_PACKAGES

ROOT = Path(__file__).resolve().parent
FINAL = ROOT.parent / "10-путь-к-единому-openapi-v2.md"
text = FINAL.read_text()
lines = text.splitlines()
product = [item for item in OPERATIONS if item["kind"] != "test"]
test_support = [item for item in OPERATIONS if item["kind"] == "test"]
assert len(product) == 122
assert len(test_support) == 5
assert len(OPERATIONS) == 127
assert Counter(item["kind"] for item in product) == {"existing": 32, "state": 26, "native": 61, "open": 3}
assert set(OPERATION_PACKAGES) == {item["operationId"] for item in OPERATIONS}
assert all(OPERATION_PACKAGES[item["operationId"]] for item in product if item["kind"] == "native")
assert all(package in {f"N-{index:02d}" for index in range(1, 15)} for packages in OPERATION_PACKAGES.values() for package in packages)
assert all(item["rpc"].strip() for item in OPERATIONS)
assert all("новый" not in item["rpc"] and "Новый" not in item["rpc"] for item in OPERATIONS if item["kind"] == "existing")
assert all(f"`{item['operationId']}`" in text for item in OPERATIONS)

schema_data = json.loads((ROOT / "schema-map.json").read_text())
assert len(schema_data["schemas"]) == 187
assert len({item["name"] for item in schema_data["schemas"]}) == 187
assert all(item["source"].strip() and item["conversion"].strip() for item in schema_data["schemas"])
assert all(f"`{item['name']}`" in text for item in schema_data["schemas"])
assert all(next(item for item in OPERATIONS if item["operationId"] == operation)["kind"] == "native" for operation in ("stopDiscovery", "listRules", "getRule", "listRuleFires", "runRule", "listArchiveScans", "deleteArchiveScan"))
review_markers = [
    "rpc ChangeUnitAggregate", "optional uint64 expected_old_size", "string via = 2",
    "rpc GetMacroStates", "rpc ListMacroRuns", "rpc TestMacro(TestMacroRequest) returns (MacroRun)",
    "double utc_offset_hours", "ModeOff off", "string source = 3; // schedule | manual",
    "oneof rule_scope", "bool dry_run", "repeated string retry_clusters",
    "UserGroupSource source", "string params = 7", "string next_page_token",
    "QueryJobResult result", "rpc ListQueryJobs", "rpc StopNodeDiscovery",
]
assert all(marker in text for marker in review_markers), [marker for marker in review_markers if marker not in text]
broken_tables = []
for index, line in enumerate(lines[:-2], 1):
    if re.fullmatch(r"\|(?:\s*:?-+:?\s*\|)+", line) and not lines[index] and lines[index + 1].startswith("|"):
        broken_tables.append(index)
assert not broken_tables, f"blank line after table separator at lines {broken_tables}"

required = [
    "## 0. Краткий вывод", "## 1. Целевое состояние", "## 2. Рекомендуемое решение",
    "## 3. Источники и ревизии", "## 4. Метод и полнота проверки",
    "## 5. Рекомендуемый проект", "## 6. Карта всех операций",
    "## 7. Полевое сопоставление", "## 8. Реестр препятствий",
    "## 9. Что менять", "## 10. Необходимые изменения NativeBL",
    "## 11. Влияние на W2C", "## 12. Порядок достижения",
    "## 13. План проверки", "## 14. Открытые вопросы", "## 15. Список источников",
    "## Приложение A. Отчёт самопроверки",
]
missing_sections = [heading for heading in required if heading not in text]
assert not missing_sections, missing_sections
assert len(OBSTACLES) == 16
assert len(NATIVE_CHANGES) == 14
assert len(OPENAPI_ALTERNATIVES) == 12
assert len(OPEN_QUESTIONS) == 2
assert len(STAGES) == 8
assert all(f"{item['id']}." in text for item in OBSTACLES + NATIVE_CHANGES + OPENAPI_ALTERNATIVES + OPEN_QUESTIONS)

references = []
invalid_references = []
semantic_openapi_errors = []
inventory = json.loads((ROOT.parent / "08-работа" / "openapi-inventory.json").read_text())
openapi_path = "/home/roman/Work/consolem/api/openapi.json"
openapi_anchors = {item["line"]: item["operationId"] for item in inventory["operations"]}
openapi_anchors.update({item["line"]: item["name"] for item in inventory["schemas"]})
openapi_lines = Path(openapi_path).read_text().splitlines()
for match in re.finditer(r"((?:/home/roman/Work/|\.\./)[^`\s]+):(\d+)", text):
    raw_path, line = match.group(1), int(match.group(2))
    path = ROOT.parents[1] / raw_path if raw_path.startswith("../") else Path(raw_path)
    valid = path.is_file() and 1 <= line <= sum(1 for _ in path.open(errors="ignore"))
    references.append((raw_path, line, valid))
    if not valid:
        invalid_references.append((raw_path, line))
    if raw_path == openapi_path:
        anchor = openapi_anchors.get(line)
        if not anchor or anchor not in openapi_lines[line - 1]:
            semantic_openapi_errors.append((line, anchor, openapi_lines[line - 1].strip()))
assert not invalid_references, invalid_references
assert not semantic_openapi_errors, semantic_openapi_errors

obstacle_coverage = {
    "П-01": {"createUnits", "patchUnit", "deleteUnit", "moveUnit", "putUnitRecordingTarget", "deleteObjects"},
    "П-02": {"listOperations", "createOperation", "getOperation", "pauseOperation", "resumeOperation", "cancelOperation", "retryFailedOperation", "revertOperation", "redoOperation"},
    "П-03": {"stream", "putStreamWatch", "listUnits", "listJournal", "getTreeChildren", "getTreePaths", "listOperations", "listRuleFires", "listAccessHistory"},
    "П-04": {item["operationId"] for item in product},
    "П-05": {"moveUnit", "deleteUnit", "runKindAction", "listRelays", "getRelay"},
    "П-06": {"listKinds", "getKind", "getCreatable", "listUnits", "getUnit", "getUnitSchema", "validateUnits", "createUnits", "patchUnit", "runUnitAction", "putUnitPtz", "deleteUnitPtz", "putUnitPreset", "deleteUnitPreset"},
    "П-07": {"patchUnit", "fetchUnitArchive", "listArchiveWatches", "createArchiveWatch", "patchArchiveWatch", "deleteArchiveWatch", "listArchiveScans", "createArchiveScan", "deleteArchiveScan"},
    "П-08": {"listRules", "getRule", "listRuleFires", "createRule", "putRule", "updateRules", "reorderRules", "testRule", "runRule", "retryRuleFire", "listRulePrompts", "answerRulePrompt", "deleteObjects"},
    "П-09": {"listSchedules", "createSchedule", "getSchedule", "putSchedule", "deleteSchedule", "listDayGroups", "createDayGroup", "getDayGroup", "putDayGroup", "deleteDayGroup", "getModes", "putModes", "getModeCurrent", "setModeCurrent", "listMaintenanceWindows", "createMaintenanceWindow", "getMaintenanceWindow", "putMaintenanceWindow", "deleteMaintenanceWindow"},
    "П-10": {"getAccess", "applyAccess", "listAccessGroups", "listStreamAccounts", "createStreamAccount", "patchStreamAccount", "deleteStreamAccount", "resetStreamAccountPassword", "syncCatalog"},
    "П-11": {"getSettings", "patchSettings", "listJournal"},
    "П-12": {"assistTurn"},
    "П-13": {"getScenarios", "putScenarios", "getScenariosStatus"},
    "П-14": {"testReset", "testClock", "testEvent", "testStreamElsewhere", "testPutKind"},
    "П-15": {"createUnitHold", "listUnitHolds", "deleteHold", "verifyHold"},
    "П-16": {"stopDiscovery"},
}
covered = set().union(*obstacle_coverage.values())
native_or_open = {item["operationId"] for item in OPERATIONS if item["kind"] in {"native", "open"}}
assert native_or_open <= covered, sorted(native_or_open - covered)
assert set(obstacle_coverage) == {item["id"] for item in OBSTACLES}

confirmed_without_reference = []
for index, line in enumerate(lines, 1):
    if "подтверждено" in line.lower() and not re.search(r"(?:/home/roman/Work/|\.\./)[^`\s]+:\d+", line):
        confirmed_without_reference.append((index, line.strip()))

forbidden = ["осуществляется", "в целях", "данный", "настоящий", "в рамках", "функционал", "оптимизация"]
forbidden_lines = [(index, line.strip()) for index, line in enumerate(lines, 1) if any(re.search(rf"\b{re.escape(word)}\b", line, re.I) for word in forbidden)]

report = [
    "# Самопроверка итогового документа",
    "",
    "Проверка выполнена скриптом после сборки документа.",
    "",
    "- Продуктовых операций: 122; test-support: 5; схем: 187.",
    "- Распределение по основным категориям: 32 existing + 26 state + 61 native + 3 open = 122.",
    f"- Ссылок `путь:строка` на существующие файлы: {len(references)}; неверных: 0; семантических ошибок строк OpenAPI: 0.",
    "- Все операции имеют явные RPC или проектируемые новые RPC; пять test-support отделены.",
    "- Все операции native/open покрыты реестром препятствий; каждая native-операция имеет пакет в матрице зависимостей.",
    "- Обязательные разделы 0–15 и приложение присутствуют.",
    "- Двенадцать альтернатив OpenAPI, 14 пакетов NativeBL, восемь этапов и два открытых вопроса присутствуют.",
    f"- Строк со словом «подтверждено» без ссылки в той же строке: {len(confirmed_without_reference)}.",
    f"- Строк с запрещёнными канцелярскими словами из project skill: {len(forbidden_lines)}.",
    "",
]
if confirmed_without_reference:
    report.extend(["## Требуют ручной оценки: формулировки подтверждения", ""])
    for number, line in confirmed_without_reference:
        report.append(f"- `{FINAL.name}:{number}` — {line}")
    report.append("")
if forbidden_lines:
    report.extend(["## Требуют ручной оценки: язык", ""])
    for number, line in forbidden_lines:
        report.append(f"- `{FINAL.name}:{number}` — {line}")
    report.append("")
if not confirmed_without_reference and not forbidden_lines:
    report.append("Ручных замечаний по этим двум проверкам нет.")
(ROOT / "самопроверка.md").write_text("\n".join(report) + "\n")
print(f"references={len(references)}")
print(f"confirmed_without_reference={len(confirmed_without_reference)}")
print(f"forbidden_language_lines={len(forbidden_lines)}")
print("audit=PASS" if not confirmed_without_reference and not forbidden_lines else "audit=REVIEW")
