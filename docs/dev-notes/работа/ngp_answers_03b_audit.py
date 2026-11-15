#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-0.3б.md (Н-35…Н-37).

1. Опорные утверждения: в строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. В таблице отображения присутствуют все 14 состояний типа 4.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_03b_audit.py > docs/dev-notes/работа/ngp_answers_03b_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.3б.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBC": "../ngp.axxon/BL/NativeBLClient/include/NativeBLClient",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp",
    "EM": "../ngp.axxon/CIS/ExecManager2",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "IDL": "../ngp.axxon/CIS/InfraServer_IDL",
    "DI": "../ngp.axxon/mmss/DeviceIpint_3",
    "MC": "../ngp.axxon/mmss/MMClient",
    "MG": "../ngp.axxon/mmss/Grabber",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers",
}

ANCHORS = [
    ("P/events/Events.proto", 22, "ET_IpDeviceStateChangedEvent = 4 [deprecated = true]"),
    ("P/events/Events.proto", 54, "ET_SItemStatus = 24 [deprecated = true]"),
    ("P/events/Events.proto", 84, "ET_ServiceStatus = 81"),
    ("P/events/Events.proto", 1183, "IPDS_CONNECTED = 0"),
    ("P/events/Events.proto", 1196, "IPDS_NOT_ENOUGH_BANDWIDTH = 13"),
    ("P/events/Events.proto", 1201, "State state = 3"),
    ("P/events/Events.proto", 1203, "ComponentRef object_id_ext = 5"),
    ("P/events/Events.proto", 2003, "message DiagnosticAlertEvent"),
    ("P/events/Events.proto", 2021, "AT_IPINT_NO_SAMPLES"),
    ("P/events/Events.proto", 2132, "message ServiceStatus"),
    ("P/events/Events.proto", 2134, "string service_name = 1"),
    ("P/events/Events.proto", 2143, "ABENDED = 4"),
    ("P/events/Events.Internal.proto", 28, "message SItemStatus"),
    ("P/events/Events.Internal.proto", 33, "option deprecated = true"),
    ("P/events/Notification.proto", 27, "bool current_node_events_only = 3"),
    ("P/events/Notification.proto", 35, "bool domain_wide = 4 [deprecated = true]"),
    ("P/events/Notification.proto", 214, "service NodeNotifier"),
    ("P/events/Internal/Notification.Internal.proto", 26, "rpc TransformJsonEvents"),
    ("P/domain/Domain.proto", 362, "bool is_activated = 25"),
    ("P/domain/Domain.proto", 388, 'reserved "version"'),
    ("NBL/ComponentConverter.cpp", 223, "camera->set_is_activated(states.GetState(c.Id()))"),
    ("NBL/ComponentConverter.cpp", 243, "states.GetState(streaming->Id())"),
    ("NBL/StateEventsBroker.cpp", 33, "out.set_is_activated(isActive)"),
    ("NBL/StateEventsBroker.cpp", 62, "SendCachedEvent"),
    ("NBL/StateEventsBroker.cpp", 64, "SendOneShotEvent"),
    ("NBL/StateEventsBroker.cpp", 113, "bool isActive(const axxonsoft::bl::events::IpDeviceStateChangedEvent_State"),
    ("NBL/StateEventsBroker.cpp", 122, "IPDS_NETWORK_FAILURE"),
    ("NBL/StateEventsBroker.cpp", 123, "IPDS_ALL_CONSUMERS_DISCONNECTED"),
    ("NBL/StateEventsBroker.cpp", 246, "return false"),
    ("NBL/StateEventsBroker.cpp", 298, "if (jsonEv->Type != ORM::JE_Device)"),
    ("NBL/EventTypeTraits.h", 124, "EventTypeTraits<::axxonsoft::bl::events::IpDeviceStateChangedEvent>"),
    ("NBL/EventTypeTraits.h", 133, "t.object_id_ext().access_point()"),
    ("NBL/EventTypeTraits.h", 152, "EventTypeTraits<::axxonsoft::bl::events::ServiceStatus>"),
    ("NBL/EventTypeTraits.h", 163, "t.service_name()"),
    ("NBL/EventTypeTraits.h", 440, "EventTypeTraits<::axxonsoft::bl::events::ObjectActivatedEvent>"),
    ("NBL/EventTypeTraits.h", 449, "o.object_id_ext().access_point()"),
    ("NBL/EventTypeTraits.h", 753, "sub.access_point()"),
    ("NBL/EventTransform.cpp", 1297, "Converter::transform(const ORM::JsonEvent& in, ::axxonsoft::bl::events::IpDeviceStateChangedEvent"),
    ("NBL/EventTransform.cpp", 1309, "IPDS_AUTHORIZATION_FAILED"),
    ("NBL/EventTransform.cpp", 1323, "if (in.Type != ORM::JE_Device)"),
    ("NBL/EventTransform.cpp", 1334, "set_access_point(id)"),
    ("NBL/EventTransform.cpp", 1694, "Converter::transform(const InfraServer::SServiceStatus& in, ::axxonsoft::bl::events::ServiceStatus"),
    ("NBL/EventTransform.cpp", 1723, "out.set_service_name(in.ServiceName.in())"),
    ("NBL/EventTransform.cpp", 1751, "Converter::transform(const InfraServer::New::SConfigChangedEvent& in, ::axxonsoft::bl::events::SharedConfigChangedEvent"),
    ("NBL/EventTransform.cpp", 1753, "RT_SHARED"),
    ("NBL/EventTransform.cpp", 3172, "Legacy::Convert(const ::axxonsoft::bl::events::ServiceStatus& in, ::axxonsoft::bl::events::SItemStatus"),
    ("NBL/Events.cpp", 64, "IpDeviceStateChangedEvent"),
    ("NBL/Events.cpp", 120, "InfraServer::SServiceStatus"),
    ("NBL/Events.cpp", 141, "ServiceStatus"),
    ("NBL/Events.cpp", 194, "accept(grpcEv)"),
    ("NBL/Events.cpp", 195, "acceptLegacyConversions"),
    ("NBL/Events.cpp", 382, "void appendCached"),
    ("NBL/Events.cpp", 398, "AppendCachedEvent"),
    ("NBL/Events.cpp", 486, "appendOrdinaryEvents"),
    ("NBL/NodeNotificationService.cpp", 48, 'APPLYED_SERVICES_EVENT_CHANNEL = "EventChannel.0/EventSupplier"'),
    ("NBL/NodeNotificationService.cpp", 52, "for (const char* channel"),
    ("NBL/DomainNotificationService.cpp", 44, "inline bool IsStrictlyLocalEvent"),
    ("NBL/DomainNotificationService.cpp", 57, "ET_HostStatusChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 63, "ET_SharedConfigChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 101, "i.subject().empty()"),
    ("NBL/DomainNotificationService.cpp", 102, "i.current_node_events_only() || IsStrictlyLocalEvent"),
    ("NBL/DomainNotificationService.cpp", 105, "m_domainWideEvents.insert"),
    ("NBL/DomainNotificationService.cpp", 109, "strictlyCurrentNode) ? m_nodeName : GetNodeName"),
    ("NBL/DomainNotificationService.cpp", 163, "m_domainWideEvents"),
    ("NBL/DomainNotificationService.cpp", 191, "m_cm->GetAvailableNodes()"),
    ("NBL/DomainNotificationService.cpp", 337, "AsyncEventReader_t"),
    ("NBL/DomainNotificationService.cpp", 339, "nodeId != m_nodeName"),
    ("NBL/DomainNotificationService.cpp", 348, "ev.set_external(external)"),
    ("NBL/DomainNotificationService.cpp", 401, 'INFRA_EVENT_CHANNEL = "ExecutionManager/EventChannel"'),
    ("NBL/DomainNotificationService.cpp", 411, "m_observer->Add(req.subscription_id(), req.filters())"),
    ("NBL/DomainNotificationService.cpp", 424, "OnPushDiagnosticEvents"),
    ("NBL/DomainNotificationService.cpp", 437, "MakeSystemError(alert)"),
    ("NBL/NodeStatesWatchdog.cpp", 409, "EnumerateHostStatuses(false, false)"),
    ("NBL/NodeStatesWatchdog.cpp", 501, "currentNodes"),
    ("NBL/NodeStatesWatchdog.cpp", 581, "MakeBinaryEvent(hostEv)"),
    ("NBL/NodeStatesWatchdog.cpp", 597, "AppendCachedEvent"),
    ("NBL/NotifierImpl.h", 198, "req.subscription_id().empty()"),
    ("NBL/NotifierImpl.h", 213, "m_supplier->Connect(subscription_id"),
    ("NBL/NotifierImpl.h", 216, "grpc::StatusCode::ALREADY_EXISTS"),
    ("NBL/NotifierImpl.h", 225, "m_supplier->Disconnect(subscription_id)"),
    ("NBL/EventSupplier.cpp", 205, "if (fCurrent && eExternal)"),
    ("NBL/EventSupplier.cpp", 208, "if (fType != eType)"),
    ("NBL/EventSupplier.cpp", 211, "fSubject.empty()"),
    ("NBL/test/TestNotifier.cpp", 1500, 'Include("", bl::events::ET_StateControlStateChangeEvent, true)'),
    ("NBL/test/TestNotifier.cpp", 1508, 'Include("", bl::events::ET_StateControlStateChangeEvent, false)'),
    ("NBL/test/TestNotifier.cpp", 1537, "BOOST_CHECK_EQUAL(s3, 3)"),
    ("NBL/test/TestNotifier.cpp", 1710, "TestDomainCachedEvent"),
    ("NBL/test/TestNotifier.cpp", 1737, "client.update(filters)"),
    ("NBC/AsyncEventReader.h", 138, "NewStub<TGrpcService>"),
    ("NBC/AsyncEventReader.h", 158, "AsyncPullEvents"),
    ("NBC/AsyncEventReader.h", 208, "grpc::ALREADY_EXISTS"),
    ("NBC/AsyncEventReader.h", 229, "wait_for(RECONNECT_TIMEOUT)"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 220, "bool Connect"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 239, "CopyCache"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 259, "void SendEvents"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 284, "CopyCache"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 357, "job->Send(in)"),
    ("EM/HostProcessSynchronizer.cpp", 629, "void NotifyCached"),
    ("EM/HostProcessSynchronizer.cpp", 634, "SendCachedEvent"),
    ("EM/HostProcessSynchronizer.cpp", 647, "void Notify(const std::string& hostProcessName"),
    ("EM/HostProcessSynchronizer.cpp", 875, "void sendEvents"),
    ("EM/HostProcessSynchronizer.cpp", 885, "NotifyCached"),
    ("IS/ConfigRepo.cpp", 837, "RT_LOCAL : nis::RT_SHARED"),
    ("IS/ConfigRepo.cpp", 855, "MakeEvent(configChanged, m_eventsScope)"),
    ("IS/SharedDatabaseManagerConsul.cpp", 60, "Notification::SCOPE_NODE"),
    ("IDL/ExecutionManager.idl", 56, "EStatus GetStatus"),
    ("IDL/ExecutionManager.idl", 57, "TServiceStatuses GetStatuses"),
    ("DI/DeviceNode.cpp", 230, "EAuthorizationFailed"),
    ("DI/DeviceNode.cpp", 236, "EHostUnreachable"),
    ("DI/DeviceNode.cpp", 240, "EGeneralConnectionError"),
    ("DI/DeviceNode.cpp", 244, "IPDS_IpintInternalFailure"),
    ("DI/Notify.cpp", 119, "if (m_lastReported == state"),
    ("DI/Notify.cpp", 144, "sp->OnNotify"),
    ("MC/GrabberCallback.cpp", 143, "static bool isCacheableEvent"),
    ("MC/GrabberCallback.cpp", 148, "IPDS_Connected"),
    ("MC/GrabberCallback.cpp", 149, "IPDS_Disconnected"),
    ("MC/GrabberCallback.cpp", 150, "IPDS_SignalRestored"),
    ("MC/GrabberCallback.cpp", 151, "IPDS_SignalLost"),
    ("MC/GrabberCallback.cpp", 161, "e.Type = ORM::JE_Device"),
    ("MC/GrabberCallback.cpp", 203, "Send(e, isCacheableEvent(st), unitId)"),
    ("MC/GrabberCallback.cpp", 212, "SendCachedEvent"),
    ("MG/Grabber.h", 41, "inline bool IsPersistent"),
    ("MG/Grabber.h", 49, "IPDS_SerialNumberValidationFailed"),
    ("MG/Grabber.h", 50, "IPDS_AllConsumersDisconnected"),
    ("MG/Grabber.h", 51, "IPDS_NetworkFailure"),
    ("GH/src/ConnectionManager.cpp", 884, "GetAvailableNodes() const override"),
]


def expand(path):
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


def structure(text):
    print("== Структура и 14 состояний ==")
    required = [
        "## 1. Н-36.", "## 2. Н-35.", "## 3. Н-37.",
        "Рекомендация для В-26", "Проверить на стенде", "## 5. Открытые вопросы",
    ]
    bad = 0
    for item in required:
        ok = item in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {item}")
    states = [
        "CONNECTED", "IPINT_INTERNAL_FAILURE", "DISCONNECTED", "SIGNAL_RESTORED",
        "SIGNAL_LOST", "AUTHORIZATION_FAILED", "ACCEPT_SETTINGS_FAILURE", "REBOOTED",
        "NETWORK_FAILURE", "CONNECTION_ERROR", "SERIAL_NUMBER_VALIDATION_FAILED",
        "DEVICE_CONFIGURATION_CHANGED", "ALL_CONSUMERS_DISCONNECTED", "NOT_ENOUGH_BANDWIDTH",
    ]
    section = text.split("### 1.3. Отображение состояний по умолчанию", 1)[1].split("### 1.4.", 1)[0]
    missing = [state for state in states if f"`{state}`" not in section]
    bad += len(missing)
    print(f"Состояний в таблице: {len(states) - len(missing)} из {len(states)}; отсутствуют: {missing or 'нет'}\n")
    return bad


def audit(text):
    print("== Ссылки заметки ==")
    tok = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for no, line in enumerate(text.splitlines(), 1):
        for match in tok.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{no} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{no} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{no} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    note_text = open(NOTE, encoding="utf-8").read()
    discrepancies = anchors() + structure(note_text) + audit(note_text)
    print(f"\nИТОГ: расхождений {discrepancies}")
