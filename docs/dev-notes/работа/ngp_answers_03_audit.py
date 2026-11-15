#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-0.3.md (Н-14, Н-28…Н-34).

1. Опорные утверждения: в указанной строке есть ожидаемый текст.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. Краткие ответы и обязательные таблицы Н-29 и Н-14: состав и число строк.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_03_audit.py > docs/dev-notes/работа/ngp_answers_03_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-0.3.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "NBC": "../ngp.axxon/BL/NativeBLClient/include/NativeBLClient",
    "NCN": "../ngp.axxon/Notification/CommonNotificationCpp",
    "IS": "../ngp.axxon/CIS/InfraServer",
    "SM": "../ngp.axxon/CIS/SecurityManager",
    "GH": "../ngp.axxon/Primitives/GrpcHelpers",
    "RC": "../ngp.axxon/Vendor/RuntimeConfig",
}

ANCHORS = [
    ("P/events/Notification.proto", 126, "Unique id provided by client"),
    ("P/events/Notification.proto", 53, "message Event"),
    ("NBL/NotifierImpl.h", 36, "genSubscriptionId"),
    ("NBL/NotifierImpl.h", 39, "GenerateUUIDString"),
    ("NBL/NotifierImpl.h", 153, "UpdateFilter"),
    ("NBL/NotifierImpl.h", 156, "NOT_FOUND"),
    ("NBL/NotifierImpl.h", 198, "req.subscription_id().empty()"),
    ("NBL/NotifierImpl.h", 208, "m_checker->GetReader"),
    ("NBL/NotifierImpl.h", 213, "m_supplier->Connect"),
    ("NBL/NotifierImpl.h", 216, "ALREADY_EXISTS"),
    ("NBL/NotifierImpl.h", 225, "m_supplier->Disconnect"),
    ("NBL/NotifierImpl.h", 230, "writer->Run()"),
    ("NBL/DomainNotificationService.cpp", 44, "IsStrictlyLocalEvent"),
    ("NBL/DomainNotificationService.cpp", 57, "ET_HostStatusChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 63, "ET_SharedConfigChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 105, "m_domainWideEvents.insert"),
    ("NBL/DomainNotificationService.cpp", 199, "m_sessionsMap[subscription] = filters"),
    ("NBL/DomainNotificationService.cpp", 205, "m_sessionsMap.erase"),
    ("NBL/DomainNotificationService.cpp", 212, "m_sessionsMap.end()"),
    ("NBL/DomainNotificationService.cpp", 336, "m_client->Bind"),
    ("NBL/DomainNotificationService.cpp", 350, "supplier->SendEvents"),
    ("NBL/DomainNotificationService.cpp", 416, "m_observer->Remove"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 223, "m_jobs.emplace"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 228, "IsShutdown()"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 239, "CopyCache"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 253, "m_jobs.erase"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 271, "sendToDynamicSubscribers(events)"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 283, "job->UpdateFilter"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 391, "sendToDynamicSubscribers(m_heartbeatMessage)"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 398, "m_heartbeatTimeout / 2"),
    ("NCN/include/CommonNotificationCpp/GenericEventSupplier.h", 468, "droppedEventsCounter"),
    ("NCN/include/CommonNotificationCpp/GenericEventSenderJob.h", 224, "m_events.size() > m_limit"),
    ("NCN/include/CommonNotificationCpp/GenericEventSenderJob.h", 229, "nrTotalEventsDropped"),
    ("NCN/include/CommonNotificationCpp/GenericEventSenderJob.h", 293, "m_shutdownOnError"),
    ("NCN/include/CommonNotificationCpp/GenericEventSenderJob.h", 362, "EventsSenderQueueLimit"),
    ("NBC/AsyncEventReader.h", 153, "req.set_subscription_id"),
    ("NBC/AsyncEventReader.h", 169, "m_persistentSubscriptionId"),
    ("NBC/AsyncEventReader.h", 208, "grpc::ALREADY_EXISTS"),
    ("NBC/AsyncEventReader.h", 231, "m_onreconnect()"),
    ("NCN/src/EventSupplierServer.cpp", 39, "EventsSupplierCacheableTTLMinutes"),
    ("RC/src/Envar.cpp", 1594, "NGP_EVENTS_SUPPLIER_WAITING_TOLERANCE_MS"),
    ("RC/src/Envar.cpp", 1599, "NGP_EVENTS_SUPPLIER_CACHEABLE_TTL_MINUTES"),
    ("RC/src/Envar.cpp", 1604, "NGP_EVENTS_SENDER_QUEUE_LIMIT"),
    ("../ngp.axxon/Notification/Notification_IDL/Notification.idl", 73, "HEARTBEAT_TIMEOUT_MS = 10000"),
    ("P/events/Events.proto", 79, "ET_ConfigChangedEvent = 44"),
    ("P/events/Events.proto", 2068, "message ConfigChangedEvent"),
    ("P/events/Events.proto", 2097, "string etag = 3"),
    ("P/events/Events.proto", 2099, "google.protobuf.Timestamp timestamp = 10"),
    ("NBL/EventTransform.cpp", 1731, "RT_LOCAL"),
    ("NBL/EventTransform.cpp", 1736, "out.set_name"),
    ("NBL/EventTransform.cpp", 1741, "out.set_etag"),
    ("NBL/EventTransform.cpp", 1753, "RT_SHARED"),
    ("IS/ConfigRepo.cpp", 821, "NotifyStatus(changes.removed"),
    ("IS/ConfigRepo.cpp", 822, "NotifyStatus(changes.modified"),
    ("IS/ConfigRepo.cpp", 823, "NotifyStatus(changes.created"),
    ("IS/ConfigRepo.cpp", 837, "RT_SHARED"),
    ("IS/ConfigRepo.cpp", 854, "packet.revision"),
    ("IS/ConfigSnapshot.h", 25, "struct SnapshotChanges"),
    ("IS/ConfigSnapshot.h", 50, "RepoRevision Revision() const"),
    ("P/config/ConfigurationService.proto", 95, "string config_name = 17"),
    ("P/config/ConfigurationService.proto", 98, "string config_etag = 18"),
    ("NBL/ConfiguratorUtils.h", 189, "set_config_name"),
    ("NBL/ConfiguratorUtils.h", 190, "set_config_etag"),
    ("NBL/TopologyProvider.cpp", 184, "changed.set_action(action)"),
    ("NBL/TopologyProvider.cpp", 185, "changed.set_id(c)"),
    ("NBL/TopologyProvider.cpp", 268, "CameraChangedEvent"),
    ("NBL/TopologyProvider.cpp", 270, "ArchiveChangedEvent"),
    ("NBL/TopologyProvider.cpp", 272, "ComponentChangedEvent"),
    ("NBL/TopologyProvider.cpp", 296, "SGroupMembershipChangedEvent evt"),
    ("NBL/TopologyProvider.cpp", 405, "m_offersCache.Load(offers)"),
    ("NBL/TopologyProvider.cpp", 419, "found->second != logicalEntry.CalculateHash()"),
    ("NBL/TopologyProvider.cpp", 452, "make_range(updates)"),
    ("NBL/TopologyProvider.cpp", 470, "m_configVersions[configName]"),
    ("NBL/ComponentModel.h", 1331, "VideoStreaming"),
    ("NBL/ComponentModel.h", 1342, "StorageSource"),
    ("NBL/ComponentModel.h", 1344, "Detector"),
    ("NBL/ComponentModel.h", 1632, "m_addedComponentsHashed"),
    ("NBL/ComponentModel.h", 1704, "set_symmetric_difference"),
    ("NBL/EventTypeTraits.h", 77, "t.id()"),
    ("NBL/EventTypeTraits.h", 435, "t.group_id()"),
    ("NBL/EventTypeTraits.h", 449, "o.object_id_ext().access_point()"),
    ("NBL/EventTypeTraits.h", 505, "s.node_name()"),
    ("NBL/EventTypeTraits.h", 796, "t.name()"),
    ("NBL/EventTypeTraits.h", 797, "t.type()"),
    ("NBL/EventTypeTraits.h", 798, "t.node_name()"),
    ("NBL/GroupsProvider.cpp", 108, "SubscribeShared"),
    ("NBL/GroupsProvider.cpp", 115, 'groups/Group.'),
    ("NBL/GroupsProvider.cpp", 116, 'relations/Relation.'),
    ("NBL/GroupManager.cpp", 166, "m_configRepo->Commit"),
    ("NBL/GroupManager.cpp", 421, "auto group = convert(g)"),
    ("NBL/GroupManager.cpp", 471, "STATE_DEAD"),
    ("NBL/GroupManager.cpp", 481, "gManager->Apply"),
    ("NBL/NodeStatesWatchdog.cpp", 409, "EnumerateHostStatuses"),
    ("NBL/NodeStatesWatchdog.cpp", 445, "bl::events::HostStatus out"),
    ("NBL/NodeStatesWatchdog.cpp", 515, "NativeBLEndpoints"),
    ("NBL/NodeStatesWatchdog.cpp", 544, "InfraServer::HOST_STOPPED"),
    ("NBL/NodeStatesWatchdog.cpp", 584, "InternalHostStatus internalHostEv"),
    ("P/domain/DomainManager.proto", 50, "NodeStateEnum.NodeState state = 2"),
    ("P/domain/DomainManager.proto", 93, "repeated Node free_nodes = 3"),
    ("NBL/DomainManager.cpp", 84, "out.set_state"),
    ("NBL/DomainManager.cpp", 114, "resp.add_nodes()"),
    ("NBL/DomainManager.cpp", 119, "resp.add_free_nodes()"),
    ("NBL/ComponentConverter.cpp", 223, "camera->set_is_activated"),
    ("NBL/ComponentConverter.cpp", 243, "states.GetState(streaming->Id())"),
    ("NBL/StateEventsBroker.cpp", 32, "bl::events::ObjectActivatedEvent out"),
    ("NBL/StateEventsBroker.cpp", 41, "set_access_point(id)"),
    ("NBL/StateEventsBroker.cpp", 62, "SendCachedEvent"),
    ("NBL/StateEventsBroker.cpp", 64, "SendOneShotEvent"),
    ("NBL/StateEventsBroker.cpp", 121, "IPDS_DISCONNECTED"),
    ("NBL/StateEventsBroker.cpp", 239, "bool GetState"),
    ("NBL/StateEventsBroker.cpp", 246, "return false"),
    ("NBL/StateEventsBroker.cpp", 304, 'value["state"].asInt()'),
    ("P/events/Events.proto", 1173, "message IpDeviceStateChangedEvent"),
    ("P/events/Events.proto", 1188, "IPDS_AUTHORIZATION_FAILED"),
    ("P/events/Events.proto", 1720, "message ObjectActivatedEvent"),
    ("P/events/Events.proto", 2031, "EAlertType alert_type = 7"),
    ("P/events/Events.proto", 2032, "string alert_description = 6"),
    ("NBL/AuthMetadataProcessor.cpp", 121, "checkAuthToken"),
    ("NBL/AuthMetadataProcessor.cpp", 158, "reader->IsExpired()"),
    ("NBL/AuthMetadataProcessor.cpp", 176, "GetActiveRoles"),
    ("NBL/EventSender.cpp", 156, "void Run()"),
    ("NBL/EventSender.cpp", 197, "WRITE_TIMEOUT(8)"),
    ("NBL/EventSender.cpp", 318, "HasUnrestrictedAccess"),
    ("NBL/EventSender.cpp", 358, "item.has_required_permissions()"),
    ("NBL/EventSender.cpp", 359, "CheckOnlyGlobalAccessGranted"),
    ("NBL/EventPermissions.h", 20, "RestrictedEvents_t"),
    ("NBL/EventPermissions.h", 37, "buildPermissions(T const& t)"),
    ("NBL/EventPermissions.h", 41, "return boost::none"),
    ("NBL/PermissionsChecker.cpp", 1755, "CheckOnlyGlobalAccessGranted"),
    ("NBL/PermissionsChecker.cpp", 1758, "has_required_global_permissions()"),
    ("SM/SecurityManagerImpl.cpp", 862, "IssueToken(sessionInfo.sid"),
    ("SM/SecurityManagerImpl.cpp", 878, "newSessionInfo.expires"),
    ("SM/SessionImpl.cpp", 127, "bool IsExpired() const override"),
    ("SM/SessionImpl.cpp", 132, "RolesRange GetActiveRoles() const override"),
    ("NBL/EventSupplier.cpp", 181, "contains(item, m_filter.include())"),
    ("NBL/EventSupplier.cpp", 205, "fCurrent && eExternal"),
    ("NBL/EventSupplier.cpp", 211, "fSubject.empty()"),
    ("NBL/EventSupplier.cpp", 223, "required_mask()"),
    ("NBL/EventSupplier.cpp", 228, "excluded_mask()"),
    ("P/maintenance/ConfigurationManager.proto", 112, "rpc GetRevisionInfo"),
    ("NBL/ConfigurationManager.cpp", 96, "UNIMPLEMENTED"),
    ("NBL/ConfigurationService.cpp", 521, "for (const std::string& uid : uidList)"),
    ("NBL/ConfigurationService.cpp", 524, "perNodeRequests[nodeId].add_unit_uids(uid)"),
    ("NBL/ConfigurationService.cpp", 1837, "for (const std::string& ap : aps)"),
    ("NBL/ConfigurationService.cpp", 1840, "perNodeRequests[nodeId].add_access_points(ap)"),
    ("NBL/BroadcastSearch.h", 195, "DEFAULT_PAGE_SIZE = 1000"),
    ("NBL/BroadcastSearch.h", 196, "req.page_size() ? req.page_size() : DEFAULT_PAGE_SIZE"),
    ("NBL/NodeService.cpp", 940, "resp.items_size() == pageSize"),
    ("RC/src/Envar.cpp", 1065, "4 * 1024 * 1024"),
    ("RC/src/Envar.cpp", 1073, "NGP_GRPC_MAX_SEND_MESSAGE_LENGTH, -1"),
    ("GH/src/GrpcServer.cpp", 117, "GRPC_ARG_MAX_RECEIVE_MESSAGE_LENGTH"),
    ("GH/src/GrpcServer.cpp", 118, "GRPC_ARG_MAX_SEND_MESSAGE_LENGTH"),
    ("GH/src/ConnectionManager.cpp", 66, "SetMaxReceiveMessageSize"),
    ("P/config/ConfigurationService.proto", 420, "rpc ListUnitsStream"),
    ("P/config/ConfigurationService.proto", 430, "rpc ListUnitsByAccessPointsStream"),
    ("NBL/ComponentModel.cpp", 1157, "EVENT_TYPES_PROP"),
    ("NBL/ComponentModel.cpp", 1167, "detector.Events.push_back"),
    ("NBL/ComponentConverter.cpp", 720, "detector->add_events()"),
    ("P/logic/Macro.proto", 698, "message Action"),
    ("P/logic/Macro.proto", 700, "oneof type"),
    ("P/logic/Macro.proto", 801, "message MacroConfig"),
    ("P/logic/Macro.proto", 811, "repeated string camera_bindings = 6"),
    ("P/logic/LogicService.proto", 491, "rpc ListMacros"),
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
        suffix = "" if ok else f"  | есть: {got.strip()[:100]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|idl|go|md|py))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(text, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            if not os.path.isfile(os.path.join(ROOT, last)):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:100].rstrip()}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


def structure():
    print("\n== Структура ответов ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0

    questions = ["Н-28", "Н-29", "Н-14", "Н-30", "Н-31", "Н-32", "Н-33", "Н-34"]
    for question in questions:
        ok = re.search(r"^- \*\*" + re.escape(question) + r": (да|нет|частично|не найдено)", text, re.M)
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] краткий ответ {question}")

    start = text.index("| Вид индекса | Действие |")
    end = text.index("\nДля событий `Cfg`", start)
    rows = [line for line in text[start:end].splitlines() if line.startswith("| ")][1:]
    kinds = {
        "Сервер (узел)",
        "Папка (группа)",
        "Камера (видеоканал)",
        "Поток",
        "Детектор",
        "Хранилище",
        "Том",
        "Привязка к архиву",
    }
    for kind in sorted(kinds):
        count = sum(line.startswith("| " + kind + " |") for line in rows)
        ok = count == 3
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] Н-29, {kind}: действий {count}")
    ok = len(rows) == 25
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] Н-29, всего строк с учётом состава папки: {len(rows)}")

    start = text.index("| Поле контракта |")
    end = text.index("`StateEventsBroker` по умолчанию", start)
    h14_rows = [line for line in text[start:end].splitlines() if line.startswith("| ")][1:]
    ok = len(h14_rows) == 5
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] Н-14, строк: {len(h14_rows)}")

    ok = "## 9. Итог для планировщика" in text
    bad += not ok
    print(f"[{'ok' if ok else 'НЕТ'}] итог для планировщика")
    print(f"Структурных расхождений: {bad}")
    return bad


if __name__ == "__main__":
    mismatches = anchors() + audit() + structure()
    print(f"\nИТОГ: расхождений {mismatches}")
    raise SystemExit(bool(mismatches))
