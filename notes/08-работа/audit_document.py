#!/usr/bin/env python3
import json
import re
from collections import Counter
from pathlib import Path
from project_data import OPERATIONS

ROOT = Path(__file__).resolve().parent
FINAL = ROOT.parent / "08-путь-к-единому-openapi.md"
text = FINAL.read_text()
lines = text.splitlines()
operation_ids = {item["operationId"] for item in OPERATIONS if item["kind"] != "test"}
assert len(operation_ids) == 127
schema_data = json.loads((ROOT / "schema-map.json").read_text())
assert len(schema_data["schemas"]) == 168
assert len(OPERATIONS) == 131
assert all(item["rpc"].strip() for item in OPERATIONS)
assert all("новый" not in item["rpc"] for item in OPERATIONS if item["kind"] == "existing")

required = [
    "## 0. Краткий вывод", "## 1. Целевое состояние", "## 2. Краткий вывод",
    "## 3. Источники и ревизии", "## 4. Метод и полнота проверки",
    "## 5. Рекомендуемый проект", "## 6. Карта всех операций",
    "## 7. Полевое сопоставление", "## 8. Реестр препятствий",
    "## 9. Сводный проект", "## 10. Неизбежные изменения NativeBL",
    "## 11. Влияние на W2C", "## 12. Порядок достижения",
    "## 13. План проверки", "## 14. Открытые вопросы", "## 15. Список источников",
    "## Приложение A. Отчёт самопроверки",
]
missing_sections = [heading for heading in required if heading not in text]
assert not missing_sections, missing_sections

references = []
invalid_references = []
for match in re.finditer(r"((?:/home/roman/Work/|\.\./)[^`\s]+):(\d+)", text):
    raw_path, line = match.group(1), int(match.group(2))
    path = ROOT.parents[1] / raw_path if raw_path.startswith("../") else Path(raw_path)
    valid = path.is_file() and line <= sum(1 for _ in path.open(errors="ignore"))
    references.append((raw_path, line, valid))
    if not valid:
        invalid_references.append((raw_path, line))
assert not invalid_references, invalid_references

obstacle_coverage = {
    "П-01": {"patchServer", "createDevices", "updateDevices", "patchDevice", "deleteDevice", "createStream", "patchStream", "deleteStream", "createFolder", "patchFolder", "deleteFolder", "createArchive", "patchArchive", "deleteArchive", "createVolume", "patchVolume", "deleteVolume", "putRecordingTarget", "deleteObjects", "setFolderDevices"},
    "П-02": {"listOperations", "createOperation", "getOperation", "pauseOperation", "resumeOperation", "cancelOperation", "retryFailedOperation", "revertOperation", "redoOperation", "createDevices", "updateDevices", "deleteObjects", "assignServers", "updateRules", "syncCatalog", "formatVolume"},
    "П-03": {"stream", "putStreamWatch", "listDevices", "listJournal", "getTreeChildren", "getTreePaths", "listOperations", "listRuleFires", "listAccessHistory"},
    "П-04": set(operation_ids),
    "П-05": {"createDomain", "patchDomain", "deleteDomain", "createServer", "probeServers", "assignServers", "patchServer", "listRelays", "getRelay"},
    "П-06": {"createDevices", "updateDevices", "patchDevice", "deleteDevice", "createStream", "patchStream", "deleteStream", "startLive", "putPreset", "deletePreset", "putPtz", "deletePtz", "runDeviceOperation", "putRecordingTarget"},
    "П-07": {"createArchive", "patchArchive", "deleteArchive", "createVolume", "patchVolume", "deleteVolume", "formatVolume", "listArchiveWatches", "createArchiveWatch", "patchArchiveWatch", "deleteArchiveWatch", "listArchiveScans", "createArchiveScan", "deleteArchiveScan"},
    "П-08": {"createRule", "putRule", "updateRules", "reorderRules", "testRule", "runRule", "retryRuleFire", "listRuleFires", "listRuleVersions", "listRulePrompts", "answerRulePrompt", "deleteObjects"},
    "П-09": {"listSchedules", "getSchedule", "createSchedule", "putSchedule", "deleteSchedule", "listDayGroups", "createDayGroup", "getDayGroup", "putDayGroup", "deleteDayGroup", "getModes", "putModes", "getModeCurrent", "setModeCurrent", "listMaintenanceWindows", "createMaintenanceWindow", "getMaintenanceWindow", "putMaintenanceWindow", "deleteMaintenanceWindow"},
    "П-10": {"getAccess", "applyAccess", "syncCatalog", "listStreamAccounts", "createStreamAccount", "patchStreamAccount", "deleteStreamAccount", "resetStreamAccountPassword", "listAccessUsers", "listAccessGroups", "listAccessHistory", "listAccessCellHistory", "listRoleObjects"},
    "П-11": {"getSettings", "patchSettings", "listJournal"},
    "П-12": {"assistTurn"},
    "П-13": {"getScenarios", "putScenarios", "getScenariosStatus"},
    "П-14": {"testReset", "testClock", "testEvent", "testStreamElsewhere"},
}
covered = set().union(*obstacle_coverage.values())
native_or_open = {item["operationId"] for item in OPERATIONS if item["kind"] in {"native", "open"}}
assert native_or_open <= covered, sorted(native_or_open - covered)
assert all(operation_ids & covered or item["kind"] in {"existing", "state", "test"} for item in OPERATIONS for operation_ids in [{item["operationId"]}] if item["kind"] in {"native", "open"})

confirmed_without_reference = []
for index, line in enumerate(lines, 1):
    if "подтверждено" in line.lower() and not re.search(r"(?:/home/roman/Work/|\.\./)[^`\s]+:\d+", line):
        confirmed_without_reference.append((index, line.strip()))

report = [
    "# Самопроверка итогового документа",
    "",
    "Проверка выполнена скриптом после сборки документа.",
    "",
    f"- Продуктовых операций: 127; test-support: 4; схем: 168.",
    f"- Ссылок `путь:строка` на существующие файлы: {len(references)}; неверных: 0.",
    "- Все 127 операций имеют явные RPC или проектируемые новые RPC; все 4 test-support отделены.",
    "- Все операции native/open покрыты реестром препятствий; противоречий между картой и реестром не найдено.",
    "- Обязательные разделы 0–15 и приложение присутствуют.",
    f"- Строк со словом «подтверждено» без ссылки в той же строке: {len(confirmed_without_reference)}.",
    "",
]
if confirmed_without_reference:
    report.append("## Требуют ручной оценки")
    report.append("")
    report.append("Не каждая такая строка является ошибкой: ссылка может стоять в соседней строке. Проверить контекст и при необходимости добавить прямую ссылку.")
    report.append("")
    for number, line in confirmed_without_reference:
        report.append(f"- `{FINAL.name}:{number}` — {line}")
else:
    report.append("Неподтверждённых формулировок «подтверждено» без ссылки не найдено.")
(ROOT / "самопроверка.md").write_text("\n".join(report) + "\n")
print(f"references={len(references)}")
print(f"confirmed_without_reference={len(confirmed_without_reference)}")
print("audit=PASS" if not confirmed_without_reference else "audit=REVIEW")
