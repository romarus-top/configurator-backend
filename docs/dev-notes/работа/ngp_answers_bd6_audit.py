#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-бд-6.md (Н-78).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Обязательные ответы и сводная таблица присутствуют.
3. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
4. Число состояний и полей proto посчитано по исходнику.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_bd6_audit.py > docs/dev-notes/работа/ngp_answers_bd6_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-бд-6.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "LS": "../ngp.axxon/BL/LogicServer",
    "LSC": "../ngp.axxon/BL/LogicServiceConfig",
    "IDL": "../ngp.axxon/BL/BL_IDL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp",
}

ANCHORS = [
    ("IDL/BusinessLayer.idl", 73, "enum EZoneState"),
    ("IDL/BusinessLayer.idl", 75, "EZS_Disarm"),
    ("IDL/BusinessLayer.idl", 76, "EZS_Arm"),
    ("IDL/BusinessLayer.idl", 77, "EZS_ArmPrivate"),
    ("NBL/CameraStateWatcher.h", 16, "EZS_Disarm"),
    ("NBL/CameraStateWatcher.h", 17, "std::string User"),
    ("LS/Zone.cpp", 121, "je.ObjectId"),
    ("LS/Zone.cpp", 126, 'anyValues["state"] = armState'),
    ("LS/Zone.cpp", 127, "EZS_ArmPrivate"),
    ("LS/Zone.cpp", 128, 'anyValues["initiator"] = initiatorStr'),
    ("LS/Zone.cpp", 137, "publishZoneState(je)"),
    ("NBL/LogicService.cpp", 1352, "zone->ChangeArmState"),
    ("LSC/Utils.cpp", 94, "initiator.UserName()"),
    ("NBL/CameraStateWatcher.cpp", 24, "JE_ZoneState"),
    ("NBL/CameraStateWatcher.cpp", 27, "jsonEvent->ObjectId"),
    ("NBL/CameraStateWatcher.cpp", 31, 'anyValues["state"].asInt()'),
    ("NBL/CameraStateWatcher.cpp", 32, "EZS_ArmPrivate"),
    ("NBL/CameraStateWatcher.cpp", 33, 'anyValues["initiator"].asString()'),
    ("NBL/CameraStateWatcher.cpp", 35, "m_stateMap[accessPoint] = zs"),
    ("NBL/CameraStateWatcher.cpp", 66, "return{}"),
    ("NBL/CameraStateWatcher.cpp", 79, "builder.Include"),
    ("NBL/CameraStateWatcher.cpp", 85, "EventChannel.0/EventSupplier"),
    ("NBL/PermissionsChecker.cpp", 720, "m_cameraStateWatcher.GetCameraState"),
    ("NBL/PermissionsChecker.cpp", 721, "EZS_ArmPrivate && cs.User == login"),
    ("NBL/PermissionsChecker.cpp", 1121, "m_cameraStateWatcher.GetCameraState"),
    ("NBL/Events.cpp", 76, "CameraArmStateEvent"),
    ("NBL/EventTransform.cpp", 1514, "JE_ZoneState"),
    ("NBL/EventTransform.cpp", 1523, "EVENT_FIELD_STATE"),
    ("NBL/EventTransform.cpp", 1526, "EVENT_FIELD_INITIATOR"),
    ("NBL/EventTransform.cpp", 1538, "set_access_point(cameraName)"),
    ("NBL/TopologyProvider.cpp", 561, "return it->second.Id()"),
    ("P/events/Events.proto", 47, "ET_CameraArmStateEvent = 21"),
    ("P/events/Events.proto", 1302, "CS_Disarm = 0"),
    ("P/events/Events.proto", 1303, "CS_Arm = 1"),
    ("P/events/Events.proto", 1304, "CS_ArmPrivate = 2"),
    ("P/events/Events.proto", 1306, "string guid = 1"),
    ("P/events/Events.proto", 1307, "string timestamp = 2"),
    ("P/events/Events.proto", 1308, "ECameraArmState state = 3"),
    ("P/events/Events.proto", 1309, "string initiator = 4"),
    ("P/events/Events.proto", 1310, "NodeRef node_info = 5"),
    ("P/events/Events.proto", 1311, "ComponentRef camera = 6"),
    ("NBL/EventTypeTraits.h", 477, "g.camera().access_point()"),
    ("NBL/DomainNotificationService.cpp", 44, "IsStrictlyLocalEvent"),
    ("NBL/DomainNotificationService.cpp", 65, "return true"),
    ("NBL/DomainNotificationService.cpp", 67, "return false"),
    ("NBL/DomainNotificationService.cpp", 105, "m_domainWideEvents.insert"),
    ("NBL/DomainNotificationService.cpp", 191, "GetAvailableNodes"),
    ("NBL/DomainNotificationService.cpp", 348, "ev.set_external(external)"),
    ("NBL/DomainNotificationService.cpp", 506, "CreateSystemSession"),
    ("LS/Zone.cpp", 847, "ZoneArmedStateEvent"),
    ("LS/Zone.cpp", 848, "SendCachedEvent"),
    ("NCN/include/CommonNotificationCpp/Connector.h", 152, "EventTopicType::Permanent"),
    ("NCN/include/CommonNotificationCpp/Connector.h", 156, "AppendCachedEvent"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 239, "m_store.cleanAndGet()"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 241, "job->Send(std::move(cache))"),
    ("NBL/EventPermissions.h", 20, "RestrictedEvents_t"),
    ("NBL/EventPermissions.h", 25, "MacroEvent"),
    ("NBL/EventPermissions.h", 41, "return boost::none"),
    ("NBL/gRpcEventsFactory.h", 37, "GetRequiredPermissions"),
    ("NBL/gRpcEventsFactory.h", 38, "mutable_required_permissions"),
    ("NBL/EventSender.cpp", 358, "item.has_required_permissions()"),
    ("NBL/EventSender.cpp", 359, "CheckOnlyGlobalAccessGranted"),
    ("internal/ngp/events.go", 84, "var subscriptionTypes"),
    ("internal/ngp/events.go", 453, "default:"),
    ("internal/ngp/events.go", 454, "return Event{}, false"),
    ("LS/Zone.cpp", 110, "m_armed.State == armState"),
    ("LS/Zone.cpp", 112, "m_timer.cancel()"),
    ("LS/Zone.cpp", 113, "return;"),
    ("LS/Zone.cpp", 150, "m_timer.expires_from_now"),
    ("LS/Zone.cpp", 158, "strong->ChangeArmState(oldState"),
    ("LS/Host.cpp", 176, "state.State = NVRBL::EZS_Arm"),
    ("LS/Host.cpp", 197, "ET_CameraArmStateEvent"),
    ("LS/Host.cpp", 209, "ReadConfigEvents"),
    ("LS/Host.cpp", 234, "zs.camera().access_point()"),
    ("LS/Host.cpp", 236, "p.second.State"),
    ("LS/Host.cpp", 238, "p.second.User"),
    ("LS/Zone.cpp", 63, 'anyValues["state"] = m_armed.State'),
    ("LS/Zone.cpp", 65, 'anyValues["initiator"]'),
    ("LS/Zone.cpp", 69, "publishZoneState(je)"),
    ("LS/Host.cpp", 111, "a.second->Activate()"),
    ("P/logic/LogicService.proto", 127, "string camera_ap = 1"),
    ("P/logic/LogicService.proto", 128, "ECameraArmState state = 2"),
    ("P/logic/LogicService.proto", 132, "google.protobuf.Duration timeout = 3"),
    ("P/logic/LogicService.proto", 526, "rpc ChangeArmState"),
    ("NBL/LogicService.cpp", 1336, "CAMERA_ACCESS_MONITORING_ARCHIVE_MANAGE"),
    ("P/logic/Macro.proto", 488, "string zone = 1"),
    ("P/logic/Macro.proto", 489, "bool new_state = 2"),
    ("P/logic/LogicService.proto", 519, "rpc LaunchMacro"),
    ("LS/ActiveMacro.cpp", 1418, "origins.Initiator.MacroEvent"),
    ("LS/ActiveMacro.cpp", 1420, "CChangeArmStateHandler"),
    ("LS/ChangeArmStateHandler.cpp", 58, "NewState ? NVRBL::EZS_Arm : NVRBL::EZS_Disarm"),
    ("P/domain/Domain.proto", 340, "bool armed = 10"),
    ("NBL/NodeService.cpp", 2140, "GetCameraArmState"),
    ("NBL/NodeService.cpp", 2143, "set_armed(cs.State != NVRBL::EZS_Disarm)"),
    ("NBL/NodeService.cpp", 937, "fillCamera"),
    ("NBL/NodeService.cpp", 999, "fillCamera"),
    ("P/events/EventHistory.proto", 26, "EEventType type = 1"),
    ("P/events/EventHistory.proto", 30, "repeated string subjects = 2"),
    ("P/events/EventHistory.proto", 208, "primitive.TimeRange range = 1"),
    ("P/events/EventHistory.proto", 513, "rpc ReadEvents"),
]

REQUIRED = [
    "**Подвопрос 1 — да.**",
    "**Подвопрос 2 — да.**",
    "**Подвопрос 3 — частично.**",
    "**Подвопрос 4 — частично.**",
    "`ET_CameraArmStateEvent` (21)",
    "`camera.access_point`",
    "`initiator`",
    "доменное",
    "без отдельного фильтра по правам",
    "отдельного унарного RPC для полного состояния с владельцем не найдено",
    "П-БД-24",
    "П-БД-25",
    "П-БД-26",
]


def expand(path):
    if path == "PermissionsChecker.cpp":
        return "../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp"
    for key in sorted(ABBR, key=len, reverse=True):
        if path.startswith(key + "/"):
            return ABBR[key] + path[len(key):]
    return path


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8", errors="replace") as handle:
        return handle.read().splitlines()


def anchors():
    print("== Опорные утверждения ==")
    bad = 0
    for path, line, text in ANCHORS:
        lines = read(expand(path))
        got = lines[line - 1] if line <= len(lines) else ""
        ok = text in got
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}" + ("" if ok else f"  | есть: {got.strip()[:90]}"))
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def required(note_lines):
    print("== Обязательные фрагменты и таблица ==")
    text = "\n".join(note_lines)
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")
    table_header = "| Событие | Поля | Локальное или доменное | Фильтр по правам | Что бакенду перечитать |"
    rows = sum(1 for line in note_lines if line.startswith("| `ET_CameraArmStateEvent` (21) |"))
    ok = table_header in text and rows == 1
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] сводная таблица, строк события: {rows}")
    print(f"Обязательных фрагментов: {len(REQUIRED)}, строк таблицы: {rows}, расхождений: {bad}\n")
    return bad


def proto_counts():
    print("== Состояния и поля proto ==")
    lines = read(expand("P/events/Events.proto"))
    states = sum(1 for line in lines[1301:1304] if re.search(r"\bCS_(?:Disarm|Arm|ArmPrivate)\s*=\s*\d+", line))
    fields = sum(1 for line in lines[1305:1311] if re.search(r"^\s*(?:string|ECameraArmState|NodeRef|ComponentRef)\s+\w+\s*=\s*\d+", line))
    bad = int(states != 3) + int(fields != 6)
    print(f"Состояний: {states}, ожидалось: 3")
    print(f"Полей CameraArmStateEvent: {fields}, ожидалось: 6")
    print(f"Расхождений: {bad}\n")
    return bad


def audit(note_lines):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|idl))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, line in enumerate(note_lines, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad


if __name__ == "__main__":
    note = open(NOTE, encoding="utf-8").read().splitlines()
    discrepancies = anchors() + required(note) + proto_counts() + audit(note)
    print(f"ИТОГ: расхождений {discrepancies}")
