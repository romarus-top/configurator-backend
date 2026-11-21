#!/usr/bin/env python3
"""Самопроверка docs/dev-notes/ngp-ответы-бд-2.md (Н-40…Н-42).

1. Проверяет опорные строки и обязательные выводы.
2. Проверяет, что CommonDeviceChangedEvent отсутствует в текущей подписке Go.
3. Проверяет все ссылки `путь:строка` заметки.

Запуск из корня configurator-backend:
    python3 docs/dev-notes/работа/ngp_answers_bd2_audit.py > docs/dev-notes/работа/ngp_answers_bd2_audit.out.txt
"""
import os
import re

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
NOTE = os.path.join(ROOT, "docs", "dev-notes", "ngp-ответы-бд-2.md")
ABBR = {
    "NBL": "../ngp.axxon/BL/NativeBL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "SM": "../ngp.axxon/CIS/SecurityManagerCommon",
}

ANCHORS = [
    ("P/domain/Domain.proto", 561, "message SearchQuery"),
    ("P/domain/Domain.proto", 574, "ACCESS_POINT = 4"),
    ("P/domain/Domain.proto", 580, "SUBSTRING = 0"),
    ("P/domain/Domain.proto", 611, "message ListCamerasRequest"),
    ("P/domain/Domain.proto", 620, "repeated string group_ids"),
    ("P/domain/Domain.proto", 624, "repeated string nodes"),
    ("P/domain/Domain.proto", 652, "string access_point"),
    ("P/domain/Domain.proto", 659, "message BatchGetCamerasRequest"),
    ("P/domain/Domain.proto", 665, "message GetCamerasByComponentsRequest"),
    ("NBL/DomainService.cpp", 101, "nodesFilter.size() == 0"),
    ("NBL/DomainService.cpp", 113, "std::find(nodesFilter.begin()"),
    ("NBL/DomainService.cpp", 172, "getSearchableNodes"),
    ("NBL/DomainService.cpp", 173, "PerformBroadcastSearch"),
    ("NBL/DomainService.cpp", 306, "split_request_by_node(req)"),
    ("NBL/DomainService.cpp", 326, "split_request_by_node(req)"),
    ("NBL/NodeService.cpp", 894, "CamerasSorted()"),
    ("NBL/NodeService.cpp", 900, "StrictLocal"),
    ("NBL/NodeService.cpp", 906, "HasCameraAccess"),
    ("NBL/NodeService.cpp", 913, "groupIds.empty()"),
    ("NBL/NodeService.cpp", 919, "camera.GroupIds()"),
    ("NBL/NodeService.cpp", 930, "search(converter, camera"),
    ("NBL/NodeService.cpp", 940, "resp.items_size() == pageSize"),
    ("NBL/NodeService.cpp", 977, "FindCameraByComponent"),
    ("NBL/NodeService.cpp", 984, "HasCameraAccess"),
    ("NBL/NodeService.cpp", 1490, "HasCameraAccess"),
    ("NBL/NodeService.cpp", 1498, "cameras.find(item.access_point())"),
    ("NBL/NodeService.cpp", 1505, "fillCamera("),
    ("P/config/ConfigurationService.proto", 128, "VM_WITH_PROPERTIES = 0x001"),
    ("P/config/ConfigurationService.proto", 130, "VM_WITH_SUB_UNITS = 0x004"),
    ("NBL/ConfigurationService.cpp", 590, "PrepareListUnit"),
    ("NBL/ConfigurationService.cpp", 600, "ListUnit"),
    ("NBL/ConfigurationService.cpp", 1764, "portion_size"),
    ("NBL/ConfigurationService.cpp", 1807, "SplitToChunks"),
    ("NBL/ConfigurationService.cpp", 1913, "GetReader"),
    ("NBL/ConfigurationService.cpp", 1922, "PrepareListUnitByAPs"),
    ("NBL/ConfigurationService.cpp", 1933, "ListUnit"),
    ("NBL/ArchiveConfigurator.cpp", 811, "PrepareListUnit"),
    ("NBL/ArchiveConfigurator.cpp", 817, "FEATURE_ACCESS_ARCHIVES_SETUP"),
    ("NBL/ArchiveConfigurator.cpp", 824, "PrepareListUnitByAPs"),
    ("NBL/ArchiveConfigurator.cpp", 840, "UNIT_TYPE_ARCHIVE"),
    ("NBL/ArchiveConfigurator.cpp", 844, 'ReplaceAccessPoint("")'),
    ("NBL/ArchiveConfigurator.cpp", 910, "storageUnit = resp.add_units()"),
    ("NBL/ArchiveConfigurator.cpp", 912, "set_access_point(archiveAP)"),
    ("NBL/ArchiveConfigurator.cpp", 937, "ListBlockVolumes"),
    ("NBL/ArchiveConfigurator.cpp", 941, "listLiveContexts"),
    ("NBL/ArchiveConfigurator.cpp", 942, "listReplications"),
    ("P/groups/GroupManager.proto", 66, "message BatchGetGroupsRequest"),
    ("P/groups/GroupManager.proto", 69, "bool with_sub_groups"),
    ("NBL/GroupManager.cpp", 531, "m_groups->getGroups()"),
    ("NBL/GroupManager.cpp", 543, "req.with_sub_groups()"),
    ("NBL/GroupManager.cpp", 549, "copyGroup"),
    ("NBL/GroupManager.cpp", 582, "GetGroupPermissions"),
    ("NBL/GroupManager.cpp", 585, "loadAllGroups"),
    ("NBL/GroupManager.cpp", 587, "for (const auto& g : groups)"),
    ("NBL/TopologyProvider.cpp", 185, "set_id(c)"),
    ("NBL/TopologyProvider.cpp", 267, "CommonDeviceChangedEvent"),
    ("NBL/TopologyProvider.cpp", 268, "CameraChangedEvent"),
    ("NBL/TopologyProvider.cpp", 270, "ArchiveChangedEvent"),
    ("NBL/TopologyProvider.cpp", 272, "ComponentChangedEvent"),
    ("NBL/TopologyProvider.cpp", 296, "SGroupMembershipChangedEvent"),
    ("NBL/TopologyProvider.cpp", 557, "BackwardLinks(component)"),
    ("NBL/TopologyProvider.cpp", 563, "findNearestCameraImpl"),
    ("NBL/ComponentModel.h", 1330, "__compPart1"),
    ("NBL/ComponentModel.h", 1342, "StorageSource"),
    ("NBL/ComponentModel.h", 1343, "MultimediaStorage"),
    ("NBL/ComponentModel.h", 1344, "Detector"),
    ("NBL/ComponentModel.cpp", 2024, "CommonDevice device(id"),
    ("NBL/ComponentModel.cpp", 2085, "createNewCommonDevice"),
    ("NBL/ComponentModel.cpp", 2091, "observer.Added(device)"),
    ("P/events/Events.proto", 1079, "message CameraChangedEvent"),
    ("P/events/Events.proto", 1110, "message ComponentChangedEvent"),
    ("P/events/Events.proto", 1124, "message ArchiveChangedEvent"),
    ("P/events/Events.proto", 1715, "message GroupMembershipChangedEvent"),
    ("P/events/Events.proto", 1717, "string group_id"),
    ("P/events/Events.proto", 2068, "message ConfigChangedEvent"),
    ("P/events/Events.proto", 2071, "string name"),
    ("P/events/Events.proto", 2103, "message SharedConfigChangedEvent"),
    ("NBL/EventTransform.cpp", 1736, "out.set_name"),
    ("NBL/EventTransform.cpp", 1741, "out.set_etag"),
    ("NBL/EventTransform.cpp", 1773, "out.set_name"),
    ("NBL/EventTransform.cpp", 2376, "out.set_group_id"),
    ("NBL/GroupsProvider.cpp", 115, 'starts_with(configName, "groups/Group.")'),
    ("NBL/GroupsProvider.cpp", 116, 'starts_with(configName, "relations/Relation.")'),
    ("P/security/ObjectsPermissions.proto", 7, "message ObjectsPermissions"),
    ("P/security/ObjectsPermissions.proto", 10, "camera_access"),
    ("P/security/ObjectsPermissions.proto", 19, "archive_access"),
    ("NBL/PermissionsChecker.cpp", 633, "for (const SRole::index_type& r : roles)"),
    ("NBL/PermissionsChecker.cpp", 637, "getGlobalPermissionsOrDefault"),
    ("NBL/PermissionsChecker.cpp", 640, "UNRESTRICTED_ACCESS_YES"),
    ("NBL/PermissionsChecker.cpp", 647, "getObjectPermissionsOrDefault"),
    ("NBL/PermissionsChecker.cpp", 654, "calcGroupPermissions"),
    ("NBL/PermissionsChecker.cpp", 663, "defaultGetter"),
    ("NBL/PermissionsChecker.cpp", 202, "getGroupPermissionsOrDefault"),
    ("NBL/PermissionsChecker.cpp", 213, "groupIdRef = std::cref(it->parent())"),
    ("NBL/PermissionsChecker.cpp", 268, "default_camera_access"),
    ("NBL/PermissionsChecker.cpp", 286, "default_archive_access"),
    ("NBL/IpintConfigurator.cpp", 161, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("NBL/IpintConfigurator.cpp", 314, "canModifyDevice"),
    ("NBL/IpintConfigurator.cpp", 319, "makeUnitOpaque"),
    ("NBL/IpintConfiguratorHelper.cpp", 2091, "makeUnitOpaque"),
    ("NBL/IpintConfiguratorHelper.cpp", 2096, "clear_properties"),
    ("NBL/ArchiveConfigurator.cpp", 2538, "TODO: check permissions"),
    ("NBL/ArchiveConfigurator.cpp", 2591, "TODO: check permissions"),
    ("NBL/PermissionsChecker.cpp", 676, "GetActiveRoles"),
    ("NBL/PermissionsChecker.cpp", 698, "ObjectsPermissions"),
    ("NBL/PermissionsChecker.cpp", 721, "EZS_ArmPrivate"),
    ("NBL/PermissionsChecker.cpp", 722, "result.HasAccess = isArmedForUser"),
    ("P/auth/Authentication.proto", 122, "bool is_unrestricted"),
    ("P/auth/Authentication.proto", 125, "string user_id"),
    ("P/auth/Authentication.proto", 128, "repeated string roles_ids"),
    ("NBL/AuthenticateService.cpp", 953, "GetActiveRoles"),
    ("NBL/AuthenticateService.cpp", 954, "add_roles_ids"),
    ("SM/include/SecurityManagerCommon/JWT.h", 45, "SessionId"),
    ("SM/include/SecurityManagerCommon/JWT.h", 61, "Subject"),
    ("SM/include/SecurityManagerCommon/JWT.h", 66, "Login"),
    ("SM/include/SecurityManagerCommon/JWT.h", 80, "Roles"),
    ("SM/src/JWT.cpp", 66, 'CLAIM_RLS = "rls"'),
    ("SM/src/JWT.cpp", 400, "CLAIM_SESSION_ID"),
    ("SM/src/JWT.cpp", 414, "CLAIM_RLS"),
    ("SM/src/JWT.cpp", 417, "CLAIM_RLS_NAME"),
    ("NBL/PermissionsChecker.cpp", 1148, "m_objects"),
    ("P/domain/Domain.proto", 170, "message Archive"),
    ("P/domain/Domain.proto", 172, "string access_point"),
    ("P/domain/Domain.proto", 185, "repeated ArchiveBinding bindings"),
    ("P/domain/Domain.proto", 700, "message ListArchivesRequest"),
    ("NBL/DomainService.cpp", 189, "GetAvailableNodes()"),
    ("NBL/DomainService.cpp", 190, "PerformBroadcastSearch"),
    ("NBL/NodeService.cpp", 1038, "ArchivesSorted()"),
    ("NBL/NodeService.cpp", 1043, "StrictLocal"),
    ("NBL/NodeService.cpp", 1049, "hasArchiveAccess"),
    ("NBL/NodeService.cpp", 76, "hasArchiveAccess"),
    ("NBL/NodeService.cpp", 93, "HasArchiveAccess"),
    ("NBL/ComponentModel.cpp", 930, "MultimediaStorage(f.AccessPoint()"),
    ("NBL/ComponentModel.cpp", 1670, "Archive(ms.Id()"),
    ("NBL/ComponentConverter.cpp", 100, "set_access_point(inLogical.Id())"),
    ("NBL/ComponentConverter.cpp", 268, "fillPrimaryInfo(a, archive"),
    ("NBL/ComponentConverter.cpp", 270, "set_storage_type"),
    ("NBL/NodeService.cpp", 2175, "VIEW_MODE_FULL"),
    ("NBL/NodeService.cpp", 457, "StorageSource"),
    ("NBL/NodeService.cpp", 459, "hasAccessToSourceByBinding"),
    ("NBL/NodesConfigurator.cpp", 166, "AddStrippedDeviceUnit"),
    ("NBL/IpintConfigurator.cpp", 2464, "set_stripped(true)"),
    ("NBL/IpintConfigurator.cpp", 2474, "reqUnit.WithProperties()"),
    ("NBL/IpintConfigurator.cpp", 2495, "return deviceUnit"),
    ("NBL/IpintConfigurator.cpp", 302, "deviceUnit = resp.add_units()"),
    ("NBL/IpintConfigurator.cpp", 323, "reqUnit.WithProperties()"),
    ("NBL/IpintConfigurator.cpp", 354, "ListVideoSources"),
    ("NBL/IpintConfigurator.cpp", 358, "reqUnit.WithSubunits()"),
    ("NBL/IpintListUnit.cpp", 837, "reqUnit.WithSubunits()"),
    ("NBL/IpintListUnit.cpp", 839, "mainConf.videoChannels"),
    ("NBL/IpintListUnit.cpp", 843, "deviceUnit->add_units()"),
    ("NBL/IpintListUnit.cpp", 853, "NgpToggleStrippedVideoChannel()"),
    ("NBL/IpintListUnit.cpp", 606, "set_stripped(stripped)"),
    ("NBL/IpintListUnit.cpp", 709, "reqUnit.WithSubunits()"),
    ("NBL/IpintListUnit.cpp", 712, "vc.streamings.size()"),
    ("NBL/IpintListUnit.cpp", 733, "vc.detectors"),
    ("NBL/IpintListUnit.cpp", 759, "FillPrivacyMaskUnit"),
    ("internal/index/load.go", 95, 'case "MultimediaStorage"'),
    ("internal/index/load.go", 118, "src.ListUnits(ctx, storageUIDs, 5)"),
    ("internal/index/load.go", 223, "src.ListUnits(ctx, uids, vmWithProperties)"),
    ("internal/ngp/cameras.go", 175, "func (c *Conn) BatchGetCameras"),
]

REQUIRED = [
    "## 1. Н-40.",
    "## 2. Н-41.",
    "## 3. Н-42.",
    "Событие → идентификатор → RPC → цена",
    "`CameraChangedEvent`",
    "`ComponentChangedEvent`",
    "`ArchiveChangedEvent`",
    "`GroupMembershipChangedEvent`",
    "`SharedConfigChangedEvent` групп",
    "`ConfigChangedEvent`",
    "CommonDeviceChangedEvent",
    "Стабильного отпечатка эффективных прав **нет**",
    "roles_ids",
    "JWT `rls`",
    "ListArchives",
    "**не равен** ребёнку узла с маской 5",
    "П-БД-16",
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
        suffix = "" if ok else f"  | есть: {got.strip()[:90]}"
        print(f"[{'ok' if ok else 'НЕТ'}] {path}:{line} ← {text}{suffix}")
    print(f"Всего опор: {len(ANCHORS)}, расхождений: {bad}\n")
    return bad


def required():
    print("== Обязательные фрагменты ==")
    text = open(NOTE, encoding="utf-8").read()
    bad = 0
    for fragment in REQUIRED:
        ok = fragment in text
        bad += not ok
        print(f"[{'ok' if ok else 'НЕТ'}] {fragment}")

    events = open(os.path.join(ROOT, "internal/ngp/events.go"), encoding="utf-8").read()
    absent = "ET_CommonDeviceChangedEvent" not in events
    bad += not absent
    print(f"[{'ok' if ok else 'НЕТ'}] ET_CommonDeviceChangedEvent отсутствует в internal/ngp/events.go")
    print(f"Всего обязательных фрагментов: {len(REQUIRED) + 1}, расхождений: {bad}\n")
    return bad


def audit():
    print("== Ссылки заметки ==")
    text = open(NOTE, encoding="utf-8").read().splitlines()
    token = re.compile(r"`([^`\s]*?\.(?:cpp|h|proto|go|md|py))?:(\d+)(?:-(\d+))?`")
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
            full = os.path.join(ROOT, last)
            if not os.path.isfile(full):
                bad += 1
                print(f"[нет файла] заметка:{number} {last}")
                continue
            lines = read(last)
            if end > len(lines) or start > end:
                bad += 1
                print(f"[вне файла] заметка:{number} {last}:{start}-{end} (строк {len(lines)})")
                continue
            print(f"заметка:{number} {last}:{start}{'-' + str(end) if end != start else ''} | {lines[start - 1].strip()[:90]}")
    print(f"\nВсего ссылок-диапазонов: {total}, ошибок: {bad}")
    return bad


if __name__ == "__main__":
    failures = anchors() + required() + audit()
    print(f"\nИТОГ: расхождений {failures}")
