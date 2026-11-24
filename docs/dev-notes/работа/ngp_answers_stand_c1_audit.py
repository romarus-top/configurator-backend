#!/usr/bin/env python3
"""Самопроверка заметки docs/dev-notes/ngp-ответы-стенд-с1.md.

1. Опорные утверждения: ожидаемый текст есть в указанной строке.
2. Все ссылки `путь:строка` заметки: файл есть, строки в пределах файла.
3. Обязательные разделы и примеры присутствуют, пары примеров идут в нужном порядке.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_stand_c1_audit.py > docs/dev-notes/работа/ngp_answers_stand_c1_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-стенд-с1.md")
ABBR = {
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "CN": "../ngp.axxon/Notification/CommonNotificationCpp",
    "MMSS": "../ngp.axxon/mmss",
    "C": "../consolem",
}

ANCHORS = [
    ("NBL/TimeZonesManager.cpp", 139, "void setTimezone"),
    ("NBL/TimeZonesManager.cpp", 146, "tzutil /s"),
    ("NBL/TimeZonesManager.cpp", 150, "--set"),
    ("NBL/TimeZonesManager.cpp", 152, "NGP::IO::Exec"),
    ("NBL/TimeZonesManager.cpp", 156, "Can't exec 'tzManager --set"),
    ("NBL/TimeZonesManager.cpp", 215, "#else"),
    ("NBL/TimeZonesManager.cpp", 219, "NGP::IO::Exec"),
    ("NBL/TimeZonesManager.cpp", 231, "set_timezone_id"),
    ("NBL/TimeZonesManager.cpp", 411, "void SetTimeZoneHandler"),
    ("NBL/TimeZonesManager.cpp", 421, "setTimezone"),
    ("NBL/TimeZonesManager.cpp", 427, "void GetTimeZoneHandler"),
    ("NBL/TimeZonesManager.cpp", 437, "fillResponse"),
    ("MMSS/TimeSynchronizer/tzManager/src/tzManager.cpp", 32, "setuid(0)"),
    ("MMSS/TimeSynchronizer/tzManager/src/tzManager.cpp", 46, "timedatectl status"),
    ("MMSS/TimeSynchronizer/tzManager/src/tzManager.cpp", 98, "timedatectl set-timezone"),
    ("P/tz/TimeZonesManager.proto", 133, "message SetTimeZoneRequest"),
    ("P/tz/TimeZonesManager.proto", 139, "message SetTimeZoneResponse"),
    ("internal/ngp/me.go", 34, "c.tz.GetTimeZone"),
    ("internal/ngp/me.go", 42, "Timezone: tz.GetCurrentTimezone().GetTimezoneId()"),
    ("P/security/SecurityService.proto", 33, "Method for unprivileged users"),
    ("P/security/SecurityService.proto", 34, "rpc CheckLogin"),
    ("P/security/SecurityService.proto", 593, "string login = 1"),
    ("P/security/SecurityService.proto", 601, "TAKEN = 1"),
    ("P/security/SecurityService.proto", 602, "FREE = 2"),
    ("P/security/SecurityService.proto", 603, "INVALID = 3"),
    ("NBL/SecurityService.cpp", 3142, "void ensureHasPermissions"),
    ("NBL/SecurityService.cpp", 3143, "USER_RIGHTS_SETUP_ACCESS_ALL"),
    ("NBL/SecurityService.cpp", 3155, "void CheckLoginHandler"),
    ("NBL/SecurityService.cpp", 3181, "CASE_SENSETIVE = false"),
    ("NBL/SecurityService.cpp", 3182, "sm->CheckLogin"),
    ("NBL/SecurityService.cpp", 3183, "CheckLoginResponse::FREE"),
    ("NBL/SecurityService.cpp", 3187, "CheckLoginResponse::TAKEN"),
    ("NBL/SecurityService.cpp", 3192, "CheckLoginResponse::UNSPECIFIED"),
    ("NBL/SecurityService.cpp", 3197, "CheckLoginResponse::INVALID"),
    ("NBL/SecurityService.cpp", 3482, "void ListUsersHandler"),
    ("NBL/SecurityService.cpp", 3490, "ensureHasPermissions(session)"),
    ("NBL/SecurityService.cpp", 3510, "sm->GetUsers"),
    ("NBL/SecurityService.cpp", 3531, "set_next_page_token"),
    ("NBL/PermissionsChecker.cpp", 1307, "HasUserRightsSetupAccess"),
    ("NBL/PermissionsChecker.cpp", 1314, "UNRESTRICTED_ACCESS_YES"),
    ("NBL/PermissionsChecker.cpp", 1317, "gp.user_rights_setup_access() >= access"),
    ("P/security/GlobalPermissions.proto", 128, "USER_RIGHTS_SETUP_ACCESS_ALL = 30"),
    ("P/security/SecurityService.proto", 343, "repeated string role_ids = 1"),
    ("P/security/SecurityService.proto", 346, "string page_token = 11"),
    ("P/security/SecurityService.proto", 354, "string next_page_token = 10"),
    ("NBL/ConfigurationService.cpp", 2486, "scheduleAddUnits"),
    ("NBL/ConfigurationService.cpp", 2487, "scheduleChangeUnits"),
    ("NBL/ConfigurationService.cpp", 2488, "scheduleRemoveUnits"),
    ("NBL/ConfigurationService.cpp", 2833, "req.removed()"),
    ("NBL/ConfigurationService.cpp", 2839, "boost::starts_with(currentUnitUid, prevUnitUid)"),
    ("NBL/ConfigurationService.cpp", 2850, "PrepareRemoveUnit"),
    ("NBL/ConfigurationService.cpp", 2859, "RemoveUnit"),
    ("NBL/IpintConfigurator.cpp", 1095, "DeviceIpintConfigurator::PrepareRemoveUnit"),
    ("NBL/IpintConfigurator.cpp", 1101, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 1122, "parsedUnitId.UnitPath.empty()"),
    ("NBL/IpintConfigurator.cpp", 1129, "state->MarkRemoved()"),
    ("NBL/ConfiguratorUtils.h", 122, "m_settings.SaveToPacket"),
    ("NBL/ConfiguratorUtils.h", 127, "h.changeSet.Removed"),
    ("NBL/IpintConfiguratorHelper.cpp", 2738, "createMembership(offers)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2781, "void Settings::createMembership"),
    ("NBL/IpintConfiguratorHelper.cpp", 2797, "MEMBERSHIP_OFFER_TYPE"),
    ("NBL/DetectorConfigurator.cpp", 2658, "class RemoveDetectorsOnCameraRemove"),
    ("NBL/DetectorConfigurator.cpp", 2665, "VIDEO_SOURCE_OFFER"),
    ("NBL/DetectorConfigurator.cpp", 2700, "state->MarkRemoved()"),
    ("NBL/DetectorConfigurator.cpp", 2714, "class RemoveSubDetectorsOnDetectorRemove"),
    ("NBL/DetectorConfigurator.cpp", 2757, "state->MarkRemoved()"),
    ("NBL/ArchiveInterceptors.cpp", 49, "class RemoveBindingOnCameraChange"),
    ("NBL/ArchiveInterceptors.cpp", 85, "ArchiveSettings& current"),
    ("NBL/ArchiveInterceptors.cpp", 91, "contexts.erase(it)"),
    ("NBL/NodesConfigurator.cpp", 304, "UNIT_TYPE_DEVICEIPINT"),
    ("NBL/NodesConfigurator.cpp", 323, "UNIT_TYPE_DEVICEIPINT"),
    ("NBL/NodesConfigurator.cpp", 325, "AddIpintUnit"),
    ("NBL/IpintConfiguratorHelper.cpp", 934, "PropertyName::DISPLAY_ID"),
    ("NBL/IpintConfiguratorHelper.cpp", 939, "SuggestObjectId"),
    ("NBL/IpintConfiguratorHelper.cpp", 957, "Settings settings{id}"),
    ("NBL/IpintConfiguratorHelper.cpp", 959, "initModel"),
    ("NBL/IpintConfiguratorHelper.cpp", 1164, "VIDEO_CHANNEL_UNITTYPE"),
    ("NBL/IpintConfiguratorHelper.cpp", 1201, "CreateNewState<IpintConfigState>"),
    ("NBL/IpintConfiguratorHelper.cpp", 1210, "return ap"),
    ("NBL/DetectorConfigurator.cpp", 2146, "SuggestObjectId"),
    ("NBL/DetectorConfigurator.cpp", 2226, "GenerateUUID"),
    ("NBL/DetectorConfigurator.cpp", 2231, "CreateNewState<DetectorConfigState>"),
    ("NBL/GroupManager.cpp", 132, "MEMBERSHIP_OFFER_TYPE"),
    ("NBL/GroupManager.cpp", 159, "packet.MetaOffers = metaOffers"),
    ("NBL/GroupManager.cpp", 166, "m_configRepo->Commit"),
    ("NBL/gRpcEventsFactory.h", 73, "inline void AppendCachedEvent"),
    ("NBL/gRpcEventsFactory.h", 78, "set_is_retransmit(isRetransmit)"),
    ("NBL/gRpcEventsFactory.h", 82, "events.add_items()"),
    ("NBL/gRpcEventsFactory.h", 83, "makeEvent(cacheablePrefix, ev.event_type(), sysEvent)"),
    ("NBL/gRpcEventsFactory.h", 86, "events.add_items()->Swap(&ev)"),
    ("NBL/gRpcEventsFactory.h", 124, "guid, false"),
    ("NBL/EventSupplier.cpp", 17, "TGrpcEventsTraits::CopyCache"),
    ("NBL/EventSupplier.cpp", 23, "AppendCachedEvent"),
    ("NBL/EventSupplier.cpp", 26, "item.second.retransmit"),
    ("NBL/EventSupplier.cpp", 71, "TGrpcEventsTraits::PushBackCached"),
    ("NBL/EventSupplier.cpp", 80, "c.retransmit = prefix.is_retransmit()"),
    ("NBL/EventSupplier.cpp", 83, "c.event = event1"),
    ("NBL/NotifierImpl.h", 120, "runPullEventsWriter(req, resp, ctx, false"),
    ("NBL/NotifierImpl.h", 188, "runPullEventsWriter(req, resp, ctx, true"),
    ("NBL/EventSender.cpp", 41, "chunkLength"),
    ("NBL/EventSender.cpp", 93, "IsCacheable(ev0)"),
    ("NBL/EventSender.cpp", 98, "mutable_cacheable()"),
    ("NBL/EventSender.cpp", 175, "m_withEventDetails"),
    ("CN/include/CommonNotificationCpp/GenericEventSupplier.h", 239, "CopyCache(m_store.cleanAndGet())"),
    ("CN/include/CommonNotificationCpp/GenericEventSupplier.h", 284, "CopyCache(m_store.cleanAndGet())"),
    ("CN/include/CommonNotificationCpp/GenericEventsCache.h", 184, "mark as retransmit events from cache"),
    ("CN/include/CommonNotificationCpp/GenericEventsCache.h", 185, "retransmit = true"),
    ("NBL/StateEventsBroker.cpp", 52, "EEventType_Name"),
    ("NBL/StateEventsBroker.cpp", 62, "SendCachedEvent"),
    ("NBL/StateEventsBroker.cpp", 64, "SendOneShotEvent"),
    ("NBL/Events.cpp", 374, "makeTypedTag"),
    ("NBL/Events.cpp", 377, "fmt::underlying(eventTypeId)"),
    ("NBL/Events.cpp", 398, "NGrpcNotification::AppendCachedEvent"),
    ("NBL/Events.cpp", 404, "c.second.retransmit"),
    ("P/events/Notification.proto", 43, "oneof subtype"),
    ("P/events/Notification.proto", 45, "CacheableEvent"),
    ("P/events/Notification.proto", 72, "Only for PullDetailedEvents"),
    ("P/events/Notification.proto", 88, "message CacheableEvent"),
    ("P/events/Events.proto", 43, "ET_HostStatusChangedEvent = 18"),
    ("P/events/Events.proto", 44, "ET_InternalHostStatus = 50"),
    ("P/events/Events.proto", 48, "ET_ObjectActivatedEvent = 22"),
    ("internal/ngp/events.go", 91, "ET_HostStatusChangedEvent"),
    ("internal/ngp/events.go", 442, "ET_ObjectActivatedEvent"),
    ("internal/ngp/events.go", 444, "ObjectActivatedEvent{}"),
    ("NBL/DomainManager.cpp", 334, "E_ADDING"),
    ("NBL/DomainManager.cpp", 364, "ForceUpdate"),
    ("NBL/DomainManager.cpp", 435, "E_REMOVING"),
    ("NBL/DomainManager.cpp", 461, "ForceUpdate"),
    ("NBL/NodeStatesWatchdog.cpp", 263, "GetNodes"),
    ("NBL/NodeStatesWatchdog.cpp", 409, "EnumerateHostStatuses"),
    ("NBL/NodeStatesWatchdog.cpp", 448, "set_domain(in.DomainName.in())"),
    ("NBL/NodeStatesWatchdog.cpp", 514, "currentStatus.DomainName.in()"),
    ("NBL/NodeStatesWatchdog.cpp", 531, "makeEvent(currentStatus"),
    ("NBL/NodeStatesWatchdog.cpp", 545, "HOST_STOPPED"),
    ("NBL/NodeStatesWatchdog.cpp", 582, "MakeBinaryEvent(hostEv)"),
    ("NBL/NodeStatesWatchdog.cpp", 585, "InternalHostStatus"),
    ("NBL/NodeStatesWatchdog.cpp", 598, "AppendCachedEvent"),
    ("NBL/EventTypeTraits.h", 500, "ET_HostStatusChangedEvent"),
    ("NBL/EventTypeTraits.h", 505, "s.node_name()"),
    ("NBL/DomainNotificationService.cpp", 57, "ET_HostStatusChangedEvent"),
    ("NBL/DomainNotificationService.cpp", 58, "ET_InternalHostStatus"),
    ("NBL/DomainNotificationService.cpp", 103, "strictlyCurrentNode"),
    ("NBL/DomainNotificationService.cpp", 111, "m_cache[node].Include"),
    ("P/events/Events.proto", 1711, "string domain = 2"),
    ("P/events/Events.proto", 1714, "EHostState status = 6"),
    ("internal/ngp/events.go", 434, "ET_HostStatusChangedEvent"),
    ("internal/ngp/events.go", 436, "HostStatus{}"),
    ("internal/live/live.go", 450, "ngp.KindConfig, ngp.KindTopology"),
    ("internal/live/live.go", 457, "ngp.KindState"),
    ("internal/live/live.go", 699, "ngp.SourceHost"),
    ("internal/live/live.go", 707, "status.Link = ev.Link"),
    ("docs/dev-notes/работа/stand_probe_factory_avdetector.out.txt", 9, "PeopleCounter"),
    ("docs/dev-notes/работа/stand_probe_factory_avdetector.out.txt", 11, "SceneDescription"),
    ("NBL/DetectorConfigurator.cpp", 99, "MOTION_DETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 100, "SCENE_DESCRIPTION_DETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 2045, "crossoneline"),
    ("NBL/DetectorConfigurator.cpp", 2048, "boost::to_lower_copy(ref.detector)"),
    ("NBL/DetectorConfigurator.cpp", 2296, "PROP_DETECTOR_TYPE"),
    ("NBL/DetectorConfigurator.cpp", 2305, "index.find(detector.get())"),
    ("NBL/DetectorConfigurator.cpp", 2435, "UNIT_TYPE_AVDETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 2446, "detector->AppDataSources"),
    ("NBL/DetectorConfigurator.cpp", 2454, "s.ParentDetector = detectorId"),
    ("NBL/DetectorConfigurator.cpp", 2542, "AddDetectorUnit"),
    ("NBL/DetectorConfigurator.cpp", 2561, "changePropertiesFromPublicParams"),
    ("NBL/DetectorConfigurator.cpp", 2933, "DetermineDetectorSubtype"),
    ("NBL/DetectorConfigurator.cpp", 2935, "AddAppDataDetectorFactory"),
    ("NBL/DetectorConfigurator.cpp", 2967, "PROP_DETECTOR_TYPE"),
    ("NBL/DetectorConfigurator.cpp", 2990, "detectorInfoRef.detector"),
    ("NBL/DetectorConfigurator.cpp", 3058, "SCENE_DESCRIPTION_DETECTOR"),
    ("NBL/DetectorConfigurator.cpp", 3059, "DetectorSubtype::FullTracker"),
    ("NBL/DetectorConfigurator.cpp", 2208, "settings.displayName.empty()"),
    ("NBL/DetectorConfigurator.cpp", 2212, "settings.displayName ="),
    ("NBL/DetectorConfigurator.cpp", 2233, "settings.GetServiceName().Qualify()"),
    ("NBL/DetectorConfigurator.cpp", 2360, "Try to find camera and stream by parentUnit"),
    ("NBL/DetectorConfigurator.cpp", 2472, "INPUT_TYPE_VIDEO"),
    ("NBL/ConfigurationService.cpp", 2707, "req.force_add_units()"),
    ("C/docs/axxon-one-coverage.html", 1011, 'detector id=\\"CrossOneLine\\"'),
    ("internal/opplan/opplan.go", 52, 'Detector: "linecross"'),
    ("proto/ngp/PIN", 1, "commit=64aaee1c65"),
]

FRAGMENTS = [
    "## 1. Н-84.",
    "## 2. Н-85.",
    "## 3. Н-86.",
    "## 4. Ф-2.",
    "## 5. Ф-6.",
    "## 6. Ф-10.",
    "**Н-84 — да.**",
    "**Н-85 — да.**",
    "**Н-86 — частично.**",
    "**Ф-2 — да.**",
    "**Ф-6 — да.**",
    "**Ф-10 — да.**",
    'event_name: "axxonsoft.bl.events.CacheableEvent"',
    'event_name: "axxonsoft.bl.events.ObjectActivatedEvent"',
    'is_retransmit: true',
    'type: "AppDataDetector"',
    'value_string: "SceneDescription"',
    'value_string: "CrossOneLine"',
    'uid: "hosts/Node1/AVDetector.1"',
    "ET_HostStatusChangedEvent",
    "HostStatus.domain",
    "SetObjectsMembership",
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


def fragments(note_text):
    print("== Разделы и обязательные примеры ==")
    bad = 0
    for text in FRAGMENTS:
        ok = text in note_text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {text}")

    pairs = [
        ("пара CacheableEvent → ObjectActivatedEvent",
         'event_name: "axxonsoft.bl.events.CacheableEvent"',
         'event_name: "axxonsoft.bl.events.ObjectActivatedEvent"'),
        ("пара SceneDescription → CrossOneLine",
         'value_string: "SceneDescription"',
         'value_string: "CrossOneLine"'),
    ]
    for name, first, second in pairs:
        a, b = note_text.find(first), note_text.find(second)
        ok = 0 <= a < b
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] порядок: {name}")
    print(f"Проверок содержимого: {len(FRAGMENTS) + len(pairs)}, расхождений: {bad}\n")
    return bad


def audit(note_lines):
    print("== Ссылки заметки ==")
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py|resx|html|txt|PIN))?:(\d+)(?:-(\d+))?`")
    last = None
    total = bad = 0
    for number, line in enumerate(note_lines, 1):
        for match in token.finditer(line):
            if match.group(1):
                last = expand(match.group(1))
            if last is None:
                continue
            start, end = int(match.group(2)), int(match.group(3) or match.group(2))
            total += 1
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end or start < 1:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}\n")
    return bad


if __name__ == "__main__":
    with open(NOTE, encoding="utf-8") as handle:
        content = handle.read()
    failures = anchors() + fragments(content) + audit(content.splitlines())
    print(f"ИТОГ: расхождений {failures}")
