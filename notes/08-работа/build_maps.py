#!/usr/bin/env python3
import json
import re
from collections import Counter
from pathlib import Path
from project_data import OPERATIONS, KIND_LABELS

ROOT = Path(__file__).resolve().parent
openapi = json.loads((ROOT / "openapi-inventory.json").read_text())
native = json.loads((ROOT / "nativebl-inventory.json").read_text())
by_id = {item["operationId"]: item for item in openapi["operations"]}
ids = [item["operationId"] for item in OPERATIONS]
assert len(ids) == 131, len(ids)
assert len(set(ids)) == 131, "duplicate operationId"
assert set(ids) == set(by_id), (set(by_id) - set(ids), set(ids) - set(by_id))
known_rpc = {f"{item['service']}.{item['rpc']}" for item in native["rpc"]}
proposed_rpc = {
    "NodeProvisioningService.ProbeAndRegister", "NodeProvisioningService.Probe",
    "LogicService.TestMacro", "LogicService.RetryMacro", "LogicService.ListMacroPrompts",
    "LogicService.AnswerMacroPrompt", "LogicService.GetScenarioStatus",
    "AutomationLibraryService.ListDayGroups", "AutomationLibraryService.ChangeDayGroups",
    "AutomationLibraryService.GetModes", "AutomationLibraryService.ChangeModes",
    "AutomationLibraryService.GetModeCurrent", "AutomationLibraryService.SetModeCurrent",
    "AutomationLibraryService.ListMaintenanceWindows", "AutomationLibraryService.ChangeMaintenanceWindows",
    "StreamAccountService.ListAccounts", "StreamAccountService.CreateAccount",
    "StreamAccountService.UpdateAccount", "StreamAccountService.DeleteAccount", "StreamAccountService.ResetPassword",
    "ArchiveWatchService.ListWatches", "ArchiveWatchService.CreateWatch",
    "ArchiveWatchService.UpdateWatch", "ArchiveWatchService.DeleteWatch",
    "TopologyService.ListRelays", "TopologyService.GetRelay",
}
used_rpc = set()
unknown = []
for item in OPERATIONS:
    item["method"] = by_id[item["operationId"]]["method"]
    item["path"] = by_id[item["operationId"]]["path"]
    item["line"] = by_id[item["operationId"]]["line"]
    for rpc in re.findall(r"[A-Z][A-Za-z]+Service\.[A-Z][A-Za-z0-9]+", item["rpc"]):
        used_rpc.add(rpc)
        if rpc not in known_rpc and rpc not in proposed_rpc:
            unknown.append((item["operationId"], rpc))
assert not unknown, unknown

counts = Counter(item["kind"] for item in OPERATIONS if item["kind"] != "test")
assert sum(counts.values()) == 127
output = {
    "counts": dict(sorted(counts.items())),
    "labels": KIND_LABELS,
    "operations": OPERATIONS,
    "validatedExistingRpc": sorted(used_rpc),
}
(ROOT / "operation-map.json").write_text(json.dumps(output, ensure_ascii=False, indent=2) + "\n")
md = [
    "# Карта операций OpenAPI → NativeBL",
    "",
    "Карта построена по программному инвентарю. Все 127 продуктовых операций и 4 операции test-support имеют явную строку. Названия существующих RPC проверены по `nativebl-inventory.json`; новые RPC помечены словом «новый».",
    "",
    "## Контрольные количества",
    "",
    "| Способ | Операций |",
    "|---|---:|",
]
for kind, count in sorted(counts.items()):
    md.append(f"| {KIND_LABELS[kind]} | {count} |")
md.extend(["", "## Операции", "", "| operationId | Метод и путь | RPC и источники | Алгоритм | Способ | Изменения | Проверка | Доказательства |", "|---|---|---|---|---|---|---|---|"])
for item in OPERATIONS:
    evidence = "<br>".join(f"`{value}`" for value in item["evidence"])
    md.append("| `{operationId}` | `{method} {path}` | {rpc} | {algorithm} | {kind} | {changes} | {verification} | {evidence} |".format(
        operationId=item["operationId"],
        method=item["method"],
        path=item["path"],
        rpc=item["rpc"].replace("|", "\\|"),
        algorithm=item["algorithm"].replace("|", "\\|"),
        kind=KIND_LABELS[item["kind"]],
        changes=item["changes"].replace("|", "\\|"),
        verification=item["verification"].replace("|", "\\|"),
        evidence=evidence,
    ))
(ROOT / "operation-map.md").write_text("\n".join(md) + "\n")
print(json.dumps(output["counts"], ensure_ascii=False, indent=2))
print(f"existing_rpc_references={len(used_rpc)}")
