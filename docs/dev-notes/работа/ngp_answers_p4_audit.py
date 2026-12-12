"""Сверяет опоры и ссылки ответов Н-203…Н-212, считает типы и поля журнала."""
from functools import cache
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/ngp-ответы-4.md"
PREFIXES = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "DB": "../ngp.axxon/Notification/EventDatabase",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers/src",
    "NBC": "../ngp.axxon/BL/NativeBLClient/include/NativeBLClient",
    "BC": "../ngp.axxon/BL/NativeBL.common/include/common",
    "HP": "../ngp.axxon/mmss/HttpPlugin",
    "C": "../consolem",
    "DRV": "/opt/AxxonSoft/Ipint.DriverPack/3.0.0",
}
ANCHORS = [
    ("NBL/EventHistoryService.cpp", 26, "add_unreachable_subjects"),
    ("NBL/EventHistoryService.cpp", 58, "1'000"),
    ("NBL/EventHistoryService.cpp", 59, "100"),
    ("NBL/EventHistoryService.cpp", 235, "Write(resp)"),
    ("NBL/EventHistoryService.cpp", 257, "returned += retPortionSize"),
    ("NBL/EventHistoryService.cpp", 286, "numeric_limits"),
    ("NBL/EventHistoryService.cpp", 294, "seconds(60)"),
    ("NBL/EventHistoryService.cpp", 307, "ForwardingFanoutCallHandler handler"),
    ("NBL/EventHistoryService.cpp", 328, "Finish"),
    ("NBL/EventHistoryService.cpp", 360, "subjects().empty()"),
    ("NBL/EventHistoryService.cpp", 378, "GetAvailableNodes"),
    ("NBC/FilterBuilder.h", 55, "GetNodeNameEx(accessPoint)"),
    ("NBL/NodeEventHistoryService.cpp", 171, "offset += results->length()"),
    ("NBL/NodeEventHistoryService.cpp", 202, "CheckAccessGranted"),
    ("NBL/NodeEventHistoryService.cpp", 736, "checkPermissions(result)"),
    ("NBL/NodeEventHistoryService.cpp", 845, "static_cast<CORBA::ULong>"),
    ("NBL/NodeEventHistoryService.cpp", 885, "ReadTextEvents"),
    ("NBL/NodeEventHistoryService.cpp", 910, "boost::all"),
    ("NBL/NodeEventHistoryService.cpp", 965, "ReadCount"),
    ("DB/CEventReader.cpp", 297, "timestamp >= '{}' AND timestamp < '{}'"),
    ("DB/CEventReader.cpp", 309, "filter.subjects"),
    ("DB/CEventReader.cpp", 324, "AND subjects @>"),
    ("DB/CEventReader.cpp", 377, "filter.textValues"),
    ("DB/CEventReader.cpp", 390, " OR event->"),
    ("DB/CEventReader.cpp", 419, "ORDER BY timestamp"),
    ("DB/CEventReader.cpp", 537, "tsVector.append(AND)"),
    ("DB/CFormalizer.cpp", 351, 'de.event_type() == "ObjectImageEvent"'),
    ("DB/EventSubscription.h", 47, "m_callbackConfigurationExstension"),
    ("DB/EventSubscription.h", 52, "m_callbackConfig()"),
    ("DB/EventSubscription.h", 57, "m_callbackText"),
    ("DB/EventSubscription.h", 74, "m_callbackConfigurationExstension"),
    ("DB/EventSubscription.h", 89, "m_callbackConfigurationExstension"),
    ("DB/EventSubscription.h", 195, "ExcludeMask"),
    ("DB/EventDatabase.cpp", 962, "Is<axxonsoft::bl::events::TextEvent>"),
    ("DB/CEventWriter.cpp", 246, "ExecAndCommit"),
    ("DB/SchemaController.cpp", 25, "NEW.event->'body'->>'timestamp'"),
    ("DB/SchemaController.cpp", 60, "NEW.event->'body'->'guid'"),
    ("DB/SchemaController.cpp", 348, "UNIQUE INDEX"),
    ("DB/SchemaController.cpp", 349, "UNIQUE INDEX"),
    ("NBL/EventTransform.cpp", 2650, "mutable_user()->set_name"),
    ("NBL/EventTransform.cpp", 2654, "set_ip_address"),
    ("NBL/EventTransform.cpp", 2720, "true"),
    ("NBL/Localizer.cpp", 2631, "HIDDEN_PARAMETER_LOCALIZED_VALUE"),
    ("NBL/ConfigurationService.cpp", 2623, "ctx.originAddress()"),
    ("NBL/SecurityService.cpp", 3958, "reportAudit"),
    ("NBL/LogicService.cpp", 1436, "m_auditor->Send"),
    ("NBL/AuthenticateService.cpp", 126, "ctx.originAddress()"),
    ("NBL/AuthenticateService.cpp", 1036, "m_auditor->UserLogin"),
    ("NBL/audit/src/AuditController.cpp", 326, "AE_JOURNAL_EXPORT"),
    ("NBL/audit/src/AuditController.cpp", 477, "session->GetLogin()"),
    ("NBL/audit/src/AuditController.cpp", 534, "microsec_clock::universal_time()"),
    ("NBL/AuditInjectionService.cpp", 103, "NgpJournalExport(getSession(ctx)"),
    ("NBL/AuditInjectionService.cpp", 167, "GetReader"),
    ("GH/NgpMetadata.cpp", 160, "FORWARDED_IP"),
    ("GH/NgpMetadata.cpp", 162, "REAL_IP"),
    ("GH/NgpMetadata.cpp", 164, "REQUEST_ORIGIN_ADDRESS"),
    ("GH/RpcContext.cpp", 54, "peer()"),
    ("HP/AuditPlugin.cpp", 46, "FEATURE_ACCESS_SYSTEM_JOURNAL"),
    ("NBL/EventPermissions.h", 20, "RestrictedEvents_t"),
    ("NBL/EventPermissions.cpp", 70, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("DB/CEventCleaner.cpp", 28, "30 * 24"),
    ("DB/CEventCleaner.cpp", 119, "retention_period().seconds()"),
    ("DB/CEventCleaner.cpp", 203, 'doCleanUp("t_text"'),
    ("NBL/src/services/ExternalDetectorService.cpp", 110, "RaiseOnePhaseEvent"),
    ("DRV/Ipint.Virtual.rep", 169, 'event id="motion"'),
    ("C/api/openapi.json", 2901, '"listJournal"'),
    ("C/api/openapi.json", 3325, '"exportJournal"'),
    ("C/api/openapi.json", 3534, '"listJournalKinds"'),
    ("C/tests/api-journal.js", 208, '"jexport"'),
]

REFERENCE = re.compile(r"`((?:[\w.-]+/)+[^/`\s:]+):(\d+)(?:-(\d+))?`")
INTERNAL_TYPES = {"ET_CounterEvent", "ET_CameraArmStateEvent", "ET_ReplicationStateEvent"}
INTERNAL_ONLY = INTERNAL_TYPES - {"ET_CameraArmStateEvent"}
TEXT_TYPES = {"ET_TextEvent"}
SETTINGS_ONLY = {"ET_DataStorageSettingsChanged"}

# Название тела отличается от кода в реестре или proto лежит отдельно.
SPECIAL_BODIES = {
    "ET_Audit": ("events/Events.proto", "AuditEvent"),
    "ET_NotificationExternal": ("events/Events.proto", "NotificationExternal"),
    "ET_ExportEvent": ("mmexport/ExportEvent.proto", "ExportEvent"),
    "ET_TimeSyncEvent": ("events/Events.Internal.proto", "TimeSyncEvent"),
}


@cache
def lines(path):
    prefix, _, rest = path.partition("/")
    file = ROOT / PREFIXES[prefix] / rest if prefix in PREFIXES else ROOT / path
    return file.read_text(encoding="utf-8").splitlines()


def source(path):
    return "\n".join(lines(path))


def audit_anchors():
    errors = 0
    for path, number, expected in ANCHORS:
        content = lines(path)
        ok = number <= len(content) and bool(expected) and expected in content[number - 1]
        errors += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{number} — {expected}")
    print(f"Опор: {len(ANCHORS)}")
    return errors


def audit_refs():
    errors = 0
    refs = REFERENCE.findall(NOTE.read_text(encoding="utf-8"))
    for path, first, last in refs:
        start, end = int(first), int(last or first)
        try:
            content = lines(path)
        except OSError:
            content = ()
        if not 1 <= start <= end <= len(content):
            errors += 1
            print(f"[НЕТ] {path}:{first}" + (f"-{last}" if last else ""))
        else:
            print(f"[ok] {path}:{first}" + (f"-{last}" if last else "") + f" — {content[start - 1].strip()}")
    print(f"Ссылок: {len(refs)} ({len(set(refs))} уникальных)")
    return errors


def fields_in_body(file, message):
    content = source("P/" + file)
    match = re.search(rf"^message {message}\b[^\n]*\n\{{\n(.*?)^\}}", content, re.M | re.S)
    if not match:
        raise ValueError(f"Тело {message} отсутствует в {file}")
    first = content.count("\n", 0, match.start()) + 1
    last = content.count("\n", 0, match.end()) + 1
    # Поля верхнего уровня плюс поля oneof на верхнем уровне. Вложенные типы остаются в proto.
    declaration = r"(?P<field>[a-z][a-z_0-9]*)\s*=\s*\d+"
    fields = []
    depth = 0
    oneof = False
    for raw in match[1].splitlines():
        line = raw.split("//", 1)[0]
        if depth == 0 and re.match(r"\s*oneof\b", line):
            oneof = True
        field = re.search(declaration, line)
        if field and (depth == 0 or (depth == 1 and oneof)):
            fields.append(field["field"])
        depth += line.count("{") - line.count("}")
        if depth == 0 and "}" in line:
            oneof = False
    return first, last, fields


def count_types():
    subscriber = source("DB/EventSubscription.h")
    includes = re.findall(r"filter\.Include\([^;]+::(ET_\w+)\);", subscriber)
    codes = set(includes)
    declared = set(re.findall(r"^\s*(ET_\w+)\s*=\s*\d+", source("P/events/Events.proto"), re.M))
    ordinary = codes - INTERNAL_ONLY - TEXT_TYPES - SETTINGS_ONLY
    storable = ordinary | INTERNAL_TYPES | TEXT_TYPES
    errors = (
        len(codes) != len(includes)
        or not codes <= declared
        or not (INTERNAL_TYPES | TEXT_TYPES | SETTINGS_ONLY) <= codes
    )
    for code in sorted(storable | {"ET_Bookmark"}):
        locations = [
            table for table, types in (
                ("t_event", ordinary), ("t_internal", INTERNAL_TYPES), ("t_text", TEXT_TYPES),
            ) if code in types
        ]
        file, message = SPECIAL_BODIES.get(code, ("events/Events.proto", code.removeprefix("ET_")))
        try:
            first, last, fields = fields_in_body(file, message)
        except ValueError as exc:
            errors += 1
            print(f"[НЕТ] {exc}")
        else:
            if not fields:
                errors += 1
            place = ", ".join(locations) or "отдельная поддержка, вне счёта подписки"
            print(f"{code} | {place} | P/{file}:{first}-{last} | {', '.join(fields)}")
    print(f"Типов в явной подписке: {len(codes)}")
    print(f"Хранимых типов в явной подписке: {len(storable)} "
          f"(t_event: {len(ordinary)}, t_internal: {len(INTERNAL_TYPES)}, t_text: {len(TEXT_TYPES)})")
    print("RPC EventHistoryService:", len(re.findall(r"^    rpc ", source("P/events/EventHistory.proto"), re.M)))
    return errors


if __name__ == "__main__":
    print("== Опоры ==")
    bad = audit_anchors()
    print("\n== Типы и поля ==")
    bad += count_types()
    print("\n== Ссылки ==")
    bad += audit_refs()
    print(f"Расхождений: {bad}")
    raise SystemExit(bool(bad))
